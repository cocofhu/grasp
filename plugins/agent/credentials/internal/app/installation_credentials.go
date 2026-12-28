package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/rs/zerolog/log"
	"gorm.io/gorm"

	"github.com/cocofhu/grasp/plugins/agent/catalog/api/clicatalog"
	"github.com/cocofhu/grasp/plugins/agent/credentials/api"
	"github.com/cocofhu/grasp/plugins/agent/credentials/api/codexoauth"
	"github.com/cocofhu/grasp/plugins/agent/credentials/api/crypto"
	"github.com/cocofhu/grasp/plugins/agent/credentials/api/envauth"
	"github.com/cocofhu/grasp/plugins/agent/credentials/internal/store"
	codehosting "github.com/cocofhu/grasp/plugins/code-hosting/hosts"
)

var credentialEnvKeyPattern = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

// validCredentialEnvKey accepts an empty key (no binding) or a plain env
// identifier that does not collide with platform-injected sandbox variables.
func validCredentialEnvKey(k string) bool {
	if k == "" {
		return true
	}
	return credentialEnvKeyPattern.MatchString(k) && !envauth.IsPlatformReservedEnvKey(k)
}

// CredentialService persists encrypted installation credentials and resolves
// UI values for runtime injection.
type CredentialService struct {
	rows        *store.Store
	devices     *store.Devices
	remove      func(context.Context, string) error
	codexHooks  CodexLoginHooks
	githubLogin func(ctx context.Context, token string) string
}

func NewCredentialService(db *gorm.DB, remove func(context.Context, string) error) *CredentialService {
	rows := store.New(db)
	if remove == nil {
		remove = (&Removal{rows: rows}).removeLocal
	}
	return &CredentialService{rows: rows, remove: remove}
}

const githubLoginLookupTimeout = 5 * time.Second

// SetGitHubLoginLookup records the account of manually entered github.com
// tokens. Other hosts are never queried, so a configured host cannot direct a
// server-side request.
func (s *CredentialService) SetGitHubLoginLookup(lookup func(ctx context.Context, token string) string) {
	s.githubLogin = lookup
}

// githubLoginMetadata is best-effort: a failed lookup still saves the token.
func (s *CredentialService) githubLoginMetadata(ctx context.Context, envKey, host, token string) map[string]any {
	token = strings.TrimSpace(token)
	if s.githubLogin == nil || envKey != envauth.EnvGitHubToken || host != GitHubDeviceHost || token == "" {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), githubLoginLookupTimeout)
	defer cancel()
	if login := strings.TrimSpace(s.githubLogin(ctx, token)); login != "" {
		return map[string]any{"githubLogin": login}
	}
	return nil
}

// githubLoginOnce remembers the lookup, including a failure, so update
// conflict retries do not query GitHub again.
func (s *CredentialService) githubLoginOnce(ctx context.Context, token string) func(envKey, host string) map[string]any {
	var (
		looked   bool
		key      string
		metadata map[string]any
	)
	return func(envKey, host string) map[string]any {
		if k := envKey + "\x00" + host; !looked || k != key {
			looked, key, metadata = true, k, s.githubLoginMetadata(ctx, envKey, host, token)
		}
		return metadata
	}
}

// validCredentialType lists the credential types supported by the installation.
func validCredentialType(t envauth.CredentialType) bool {
	switch envauth.CredentialType(strings.ToLower(strings.TrimSpace(string(t)))) {
	case envauth.CredentialTypeAI, envauth.CredentialTypeGit, envauth.CredentialTypeSSH, envauth.CredentialTypeMCP, envauth.CredentialTypeCustom:
		return true
	default:
		return false
	}
}

func defaultCredentialEnvKey(in CredentialInput) string {
	t := envauth.CredentialType(strings.ToLower(strings.TrimSpace(string(in.Type))))
	p := strings.ToLower(strings.TrimSpace(in.Provider))
	switch t {
	case envauth.CredentialTypeAI:
		return envauth.ToolCredentialEnvKey(p)
	case envauth.CredentialTypeGit:
		return codehosting.Builtins().CredentialEnv(p)
	case envauth.CredentialTypeSSH:
		return envauth.EnvGitSSHPrivateKey
	} //exhaustive:ignore Only these credential types can supply a built-in environment key.
	return ""
}

// normalizeKnownHosts validates the optional known_hosts text of an SSH key.
// Line endings become LF and surrounding blank space is dropped; lines are kept.
func normalizeKnownHosts(purpose envauth.CredentialPurpose, raw *string) (string, error) {
	if purpose != envauth.CredentialPurposeSSH {
		return "", ErrCredentialPurpose
	}
	if strings.ContainsRune(*raw, 0) {
		return "", ErrCredentialKnownHosts
	}
	return strings.TrimSpace(strings.ReplaceAll(*raw, "\r\n", "\n")), nil
}

func credentialView(row store.Credential) CredentialView {
	return CredentialView{
		Purpose: row.Purpose, Issuer: row.Issuer, ToolID: row.ToolID, SecretKind: string(row.SecretKind), Host: row.Host, SecretRevision: row.SecretRevision,
		ID: row.ID, Type: string(row.Type), Provider: row.Provider,
		Name: row.Name, Target: row.Target, TargetID: row.Target, EnvKey: row.EnvKey, KnownHosts: row.KnownHosts,
		Masked: func() string {
			if strings.TrimSpace(row.ValueEnc) == "" {
				return ""
			}
			return "••••••••"
		}(), Configured: strings.TrimSpace(row.ValueEnc) != "",
		Enabled: row.Enabled, RevokedAt: row.RevokedAt, Metadata: row.Metadata,
		CreatedAt: row.CreatedAt, UpdatedAt: row.UpdatedAt,
	}
}

func (s *CredentialService) List() ([]CredentialView, error) {
	rows, err := s.rows.List()
	if err != nil {
		return nil, err
	}
	out := make([]CredentialView, 0, len(rows))
	for _, row := range rows {
		if !currentCredential(row) {
			continue
		}
		v := credentialView(row)
		if s.codexHooks != nil && codexLoginUsable(row) {
			v.CodexLogin = s.codexHooks.CodexLoginInfo(row.ID)
		}
		out = append(out, v)
	}
	return out, nil
}

// Create stores a new encrypted credential. Plaintext is accepted only on
// write and is never returned by this service. Client metadata is ignored;
// only server-side sign-in flows and the github.com account lookup record it.
func (s *CredentialService) Create(in CredentialInput) (CredentialView, error) {
	return s.create(context.Background(), in, nil)
}

func (s *CredentialService) create(ctx context.Context, in CredentialInput, metadata map[string]any) (CredentialView, error) {
	return s.createWithID(ctx, "cred-"+uuid.NewString()[:12], in, metadata)
}

// A committed create can outlive the Redis cleanup. The encrypted result
// reserves its credential ID before SQL so a takeover cannot insert twice.
func (s *CredentialService) createDevice(ctx context.Context, req *deviceRequest, in CredentialInput, metadata map[string]any) (CredentialView, error) {
	id := req.Result.NewID
	if id == "" {
		return CredentialView{}, ErrCredentialNotFound
	}
	view, err := s.get(ctx, id)
	if errors.Is(err, ErrCredentialNotFound) {
		return s.createWithID(ctx, id, in, metadata)
	}
	if err != nil {
		return CredentialView{}, err
	}
	if view.Provider != in.Provider || view.SecretRevision != 1 || !view.Configured || view.RevokedAt != nil {
		return CredentialView{}, ErrCredentialNotFound
	}
	return view, nil
}

func (s *CredentialService) createWithID(ctx context.Context, id string, in CredentialInput, metadata map[string]any) (CredentialView, error) {
	if err := normalizeCredentialDomainInput(&in); err != nil {
		return CredentialView{}, err
	}
	in.Type = envauth.CredentialType(strings.ToLower(strings.TrimSpace(string(in.Type))))
	in.Provider = strings.TrimSpace(in.Provider)
	in.Name = strings.TrimSpace(in.Name)
	in.EnvKey = strings.TrimSpace(in.EnvKey)
	if in.Type == envauth.CredentialTypeUnset || !validCredentialType(in.Type) {
		return CredentialView{}, ErrCredentialType
	}
	if in.Name == "" {
		return CredentialView{}, ErrCredentialName
	}
	if in.EnvKey == "" && in.Purpose != envauth.CredentialPurposeModelAPI {
		in.EnvKey = defaultCredentialEnvKey(in)
	}
	if !validCredentialEnvKey(in.EnvKey) {
		return CredentialView{}, ErrCredentialEnvKey
	}
	if in.Purpose == envauth.CredentialPurposeCustom || in.Purpose == envauth.CredentialPurposeMCP {
		if envauth.IsSecretEnvKey(in.EnvKey) || envauth.IsGitAuthorizationEnvKey(in.EnvKey) {
			return CredentialView{}, ErrCredentialEnvKey
		}
	} else if in.Purpose != envauth.CredentialPurposeModelAPI && in.EnvKey != defaultCredentialEnvKey(in) {
		return CredentialView{}, ErrCredentialEnvKey
	}
	if in.Type == envauth.CredentialTypeCustom && strings.TrimSpace(in.EnvKey) == "" && strings.TrimSpace(in.Target) == "" && strings.TrimSpace(in.TargetID) == "" {
		return CredentialView{}, ErrCredentialTarget
	}
	if strings.TrimSpace(in.Value) == "" {
		return CredentialView{}, errors.New("credential value is required")
	}
	knownHosts := ""
	if in.KnownHosts != nil {
		var err error
		if knownHosts, err = normalizeKnownHosts(in.Purpose, in.KnownHosts); err != nil {
			return CredentialView{}, err
		}
	}
	taken, ok, err := s.credentialAliasTaken(ctx, in.EnvKey, in.Name, "")
	if err != nil {
		return CredentialView{}, err
	}
	if ok {
		return CredentialView{}, &CredentialAliasTakenError{Alias: taken}
	}
	if err := rejectCodexLoginValue(in.Provider, in.EnvKey, in.Value); err != nil {
		return CredentialView{}, err
	}
	if err := rejectKimiCodeLoginValue(in.ToolID, in.Provider, in.EnvKey, in.Value); err != nil {
		return CredentialView{}, err
	}
	if metadata == nil && in.Purpose == envauth.CredentialPurposeGit {
		metadata = s.githubLoginMetadata(ctx, in.EnvKey, in.Host, in.Value)
	}
	enc, err := crypto.Encrypt(in.Value)
	if err != nil {
		return CredentialView{}, fmt.Errorf("encrypt credential: %w", err)
	}
	target := strings.TrimSpace(in.Target)
	if target == "" {
		target = strings.TrimSpace(in.TargetID)
	}
	now := time.Now()
	row := store.Credential{ID: id,
		Purpose: in.Purpose, Issuer: in.Issuer, ToolID: in.ToolID, SecretKind: in.SecretKind, Host: in.Host, SecretRevision: 1,
		Type: in.Type, Provider: in.Provider, Name: in.Name, Target: target,
		EnvKey: in.EnvKey, ValueEnc: enc, KnownHosts: knownHosts, Metadata: metadata,
		Enabled: in.Enabled == nil || *in.Enabled, CreatedAt: now, UpdatedAt: now}
	if err := s.rows.Create(ctx, &row); err != nil {
		return CredentialView{}, err
	}
	s.notifyCodexLogin(row, true)
	return credentialView(row), nil
}

// Update edits metadata and optionally rotates/clears the secret. A rotated
// or cleared secret drops sign-in metadata (e.g. the GitHub account), which
// described the previous secret; a rotated github.com token is looked up again.
func (s *CredentialService) Update(id string, in CredentialInput) (CredentialView, error) {
	return s.update(context.Background(), id, in, nil)
}

func (s *CredentialService) update(ctx context.Context, id string, in CredentialInput, metadata map[string]any) (CredentialView, error) {
	// A renewal can rotate the secret after this request reads it. Rebuild the
	// edit from the current row on conflict instead of restoring the old login.
	githubLogin := s.githubLoginOnce(ctx, in.Value)
	for range 5 {
		view, err := s.updateOnce(ctx, id, in, metadata, githubLogin, nil)
		if !errors.Is(err, errCredentialUpdateConflict) {
			return view, err
		}
	}
	return CredentialView{}, errCredentialUpdateConflict
}

var errCredentialUpdateConflict = errors.New("credential changed during update; please retry")

// A replay after a lost Redis cleanup must not rotate the credential again
// or overwrite a newer login. The SQL write also checks the revision.
func (s *CredentialService) updateDevice(ctx context.Context, req *deviceRequest, in CredentialInput, metadata map[string]any) (CredentialView, error) {
	return s.updateOnce(ctx, req.CredentialID, in, metadata, s.githubLoginOnce(ctx, in.Value), &req.Revision)
}

func (s *CredentialService) updateOnce(ctx context.Context, id string, in CredentialInput, metadata map[string]any, githubLogin func(envKey, host string) map[string]any, expected *uint64) (CredentialView, error) {
	row, readErr := s.rows.Get(ctx, strings.TrimSpace(id))
	if readErr != nil {
		if errors.Is(readErr, gorm.ErrRecordNotFound) {
			return CredentialView{}, ErrCredentialNotFound
		}
		return CredentialView{}, readErr
	}
	if !currentCredential(row) {
		return CredentialView{}, ErrCredentialNotFound
	}
	if expected != nil && row.SecretRevision != *expected {
		return CredentialView{}, ErrCredentialNotFound
	}
	previousValue, previousRevision := row.ValueEnc, row.SecretRevision
	if err := mergeCredentialDomain(&row, &in); err != nil {
		return CredentialView{}, err
	}
	if err := s.applyCredentialFields(ctx, &row, in); err != nil {
		return CredentialView{}, err
	}
	if err := applyCredentialSecret(&row, in, metadata, githubLogin); err != nil {
		return CredentialView{}, err
	}
	row.UpdatedAt = time.Now()
	updated, err := s.rows.Update(ctx, &row, previousValue, previousRevision)
	if err != nil {
		return CredentialView{}, err
	}
	if updated == 0 {
		return CredentialView{}, errCredentialUpdateConflict
	}
	s.notifyCodexLogin(row, row.SecretRevision != previousRevision)
	return credentialView(row), nil
}

func mergeCredentialDomain(row *store.Credential, in *CredentialInput) error {
	if in.Purpose != envauth.CredentialPurposeUnset || row.Purpose != envauth.CredentialPurposeUnset {
		if in.Purpose != envauth.CredentialPurposeUnset && in.Purpose != row.Purpose {
			return ErrCredentialPurpose
		}
		if in.Purpose == envauth.CredentialPurposeUnset {
			in.Purpose = row.Purpose
		}
		if in.Issuer == "" {
			in.Issuer = row.Issuer
		}
		if in.ToolID == "" {
			in.ToolID = row.ToolID
		}
		if in.SecretKind == envauth.CredentialSecretKindUnset {
			in.SecretKind = row.SecretKind
		}
		// A metadata-only edit or key rotation keeps the provider identity. The
		// issuer may be a free-form display name, not a legacy tool provider.
		if in.Provider == "" {
			in.Provider = row.Provider
		}
		if in.Host == "" {
			in.Host = row.Host
		}
		if err := normalizeCredentialDomainInput(in); err != nil {
			return err
		}
		row.Purpose, row.Issuer, row.ToolID, row.SecretKind, row.Host = in.Purpose, in.Issuer, in.ToolID, in.SecretKind, in.Host
	}
	return nil
}

func (s *CredentialService) applyCredentialFields(ctx context.Context, row *store.Credential, in CredentialInput) error {
	if v := strings.TrimSpace(string(in.Type)); v != "" {
		credentialType := envauth.CredentialType(strings.ToLower(v))
		if !validCredentialType(credentialType) {
			return ErrCredentialType
		}
		row.Type = credentialType
	}
	if strings.TrimSpace(in.Provider) != "" {
		row.Provider = strings.TrimSpace(in.Provider)
	}
	nameChanged := strings.TrimSpace(in.Name) != ""
	if nameChanged {
		row.Name = strings.TrimSpace(in.Name)
	}
	if strings.TrimSpace(in.Target) != "" {
		row.Target = strings.TrimSpace(in.Target)
	}
	if strings.TrimSpace(in.TargetID) != "" {
		row.Target = strings.TrimSpace(in.TargetID)
	}
	if strings.TrimSpace(in.EnvKey) != "" {
		row.EnvKey = strings.TrimSpace(in.EnvKey)
	}
	if !validCredentialEnvKey(row.EnvKey) {
		return ErrCredentialEnvKey
	}
	if row.Purpose == envauth.CredentialPurposeCustom || row.Purpose == envauth.CredentialPurposeMCP {
		if envauth.IsSecretEnvKey(row.EnvKey) || envauth.IsGitAuthorizationEnvKey(row.EnvKey) {
			return ErrCredentialEnvKey
		}
	} else if row.Purpose != envauth.CredentialPurposeModelAPI && row.EnvKey != defaultCredentialEnvKey(CredentialInput{Type: row.Type, Provider: row.Provider, SecretKind: row.SecretKind}) {
		return ErrCredentialEnvKey
	}
	if nameChanged {
		taken, ok, err := s.credentialAliasTaken(ctx, row.EnvKey, row.Name, row.ID)
		if err != nil {
			return err
		}
		if ok {
			return &CredentialAliasTakenError{Alias: taken}
		}
	}
	if in.Enabled != nil {
		row.Enabled = *in.Enabled
	}
	if row.Type == envauth.CredentialTypeCustom && strings.TrimSpace(row.EnvKey) == "" && strings.TrimSpace(row.Target) == "" {
		return ErrCredentialTarget
	}
	return nil
}

func applyCredentialSecret(row *store.Credential, in CredentialInput, metadata map[string]any, githubLogin func(envKey, host string) map[string]any) error {
	knownHostsChanged := false
	if in.KnownHosts != nil {
		knownHosts, err := normalizeKnownHosts(row.Purpose, in.KnownHosts)
		if err != nil {
			return err
		}
		knownHostsChanged = knownHosts != row.KnownHosts
		row.KnownHosts = knownHosts
	}
	if row.RevokedAt != nil && in.Enabled == nil && strings.TrimSpace(in.Value) != "" {
		row.RevokedAt = nil
		row.Enabled = true
	}
	if !in.Clear && in.Value != "" {
		if err := rejectCodexLoginValue(row.Provider, row.EnvKey, in.Value); err != nil {
			return err
		}
		if err := rejectKimiCodeLoginValue(row.ToolID, row.Provider, row.EnvKey, in.Value); err != nil {
			return err
		}
	}
	if in.Clear {
		row.ValueEnc = ""
		row.SecretRevision = nextSecretRevision(row.SecretRevision)
		row.Metadata = metadata
	} else if strings.TrimSpace(in.Value) != "" {
		if metadata == nil && row.Purpose == envauth.CredentialPurposeGit {
			metadata = githubLogin(row.EnvKey, row.Host)
		}
		enc, err := crypto.Encrypt(in.Value)
		if err != nil {
			return fmt.Errorf("encrypt credential: %w", err)
		}
		row.ValueEnc = enc
		row.SecretRevision = nextSecretRevision(row.SecretRevision)
		row.Metadata = metadata
	} else if knownHostsChanged {
		row.SecretRevision = nextSecretRevision(row.SecretRevision)
	}
	return nil
}

func (s *CredentialService) Revoke(id string) error {
	if _, err := s.Get(id); err != nil {
		return err
	}
	now := time.Now()
	updated, err := s.rows.Revoke(id, now)
	if err != nil {
		return err
	}
	if updated == 0 {
		return ErrCredentialNotFound
	}
	s.forgetCodexLogin(id)
	return nil
}

// Clear removes the secret from an explicitly created credential. Its current
// metadata remains editable; no replacement row or default slot is created.
func (s *CredentialService) Clear(id string) error {
	id = strings.TrimSpace(id)
	row, err := s.rows.Get(context.Background(), id)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return ErrCredentialNotFound
		}
		return err
	}
	if !currentCredential(row) {
		return ErrCredentialNotFound
	}
	updated, err := s.rows.Clear(id, time.Now())
	if err != nil {
		return err
	}
	if updated == 0 {
		return ErrCredentialNotFound
	}
	s.forgetCodexLogin(id)
	return nil
}

// Remove deletes a credential row. For a model_api account the model
// connections bound to it go in the same transaction; other references (model
// configurations, repository credentials) are kept and fail closed when resolved.
// Clear only wipes the secret and keeps the row.
func (s *CredentialService) Remove(id string) error {
	id = strings.TrimSpace(id)
	if id == "" {
		return ErrCredentialNotFound
	}
	err := s.remove(context.Background(), id)
	if err == nil {
		s.forgetCodexLogin(id)
	}
	return err
}

// Get returns one credential view. The secret is never included.
func (s *CredentialService) Get(id string) (CredentialView, error) {
	return s.get(context.Background(), id)
}

func (s *CredentialService) get(ctx context.Context, id string) (CredentialView, error) {
	row, readErr := s.rows.Get(ctx, strings.TrimSpace(id))
	if readErr != nil {
		if errors.Is(readErr, gorm.ErrRecordNotFound) {
			return CredentialView{}, ErrCredentialNotFound
		}
		return CredentialView{}, readErr
	}
	if !currentCredential(row) {
		return CredentialView{}, ErrCredentialNotFound
	}
	return credentialView(row), nil
}

func credentialAliasKey(name string) string {
	return strings.ToLower(strings.TrimSpace(name))
}

// credentialAliasTaken reports the existing display alias when another row of
// the same env key (the kind) already uses this name. Comparison trims and
// ignores case. exceptID is the row being renamed. A query error is returned
// to the caller; it is not treated as "alias available".
func (s *CredentialService) credentialAliasTaken(ctx context.Context, envKey, name, exceptID string) (string, bool, error) {
	envKey = strings.TrimSpace(envKey)
	want := credentialAliasKey(name)
	if envKey == "" || want == "" {
		return "", false, nil
	}
	rows, err := s.rows.ListByEnvKey(ctx, envKey)
	if err != nil {
		return "", false, err
	}
	for _, row := range rows {
		if row.ID == exceptID || !currentCredential(row) {
			continue
		}
		if credentialAliasKey(row.Name) == want {
			return strings.TrimSpace(row.Name), true, nil
		}
	}
	return "", false, nil
}

func credentialEnvRow(row store.Credential) bool {
	if !currentCredential(row) || row.Purpose != envauth.CredentialPurposeMCP && row.Purpose != envauth.CredentialPurposeCustom {
		return false
	}
	if row.Type != envauth.CredentialTypeMCP && row.Type != envauth.CredentialTypeCustom {
		return false
	}
	key := strings.TrimSpace(row.EnvKey)
	return key != "" && !envauth.IsSecretEnvKey(key) && !envauth.IsGitAuthorizationEnvKey(key) && !envauth.IsPlatformReservedEnvKey(key)
}

// ResolveSelectedValue returns one credential's env key and plaintext.
// An unknown, cleared, or empty secret returns ok=false and never substitutes
// another row of the same kind.
func (s *CredentialService) ResolveSelectedValue(credentialID string) (string, string, bool) {
	credentialID = strings.TrimSpace(credentialID)
	if s == nil || s.rows == nil || credentialID == "" {
		return "", "", false
	}
	row, err := s.rows.GetEnabled(credentialID)
	if err != nil || !currentCredential(row) || strings.TrimSpace(row.ValueEnc) == "" {
		return "", "", false
	}
	dec, err := crypto.Decrypt(row.ValueEnc)
	if err != nil || strings.TrimSpace(dec) == "" {
		log.Warn().Err(err).Str("credential", row.ID).Msg("skip undecryptable installation credential")
		return "", "", false
	}
	return strings.TrimSpace(row.EnvKey), dec, true
}

// ResolveGitValue reads the secret, host and SSH known_hosts together. A host is never inferred
// from the Agent's scope or the repository that happened to request the token.
func (s *CredentialService) ResolveGitValue(id string) (envauth.GitCredentialValue, bool) {
	var value envauth.GitCredentialValue
	if s == nil || s.rows == nil || strings.TrimSpace(id) == "" {
		return value, false
	}
	row, readErr := s.rows.GetEnabled(strings.TrimSpace(id))
	if readErr != nil || !currentCredential(row) || row.ValueEnc == "" || row.Purpose != envauth.CredentialPurposeGit && row.Purpose != envauth.CredentialPurposeSSH {
		return value, false
	}
	if row.Purpose == envauth.CredentialPurposeGit {
		var err error
		value.Host, err = codehosting.CredentialOrigin(row.Provider, row.Host)
		if err != nil {
			return envauth.GitCredentialValue{}, false
		}
	}
	secret, err := crypto.Decrypt(row.ValueEnc)
	if err != nil || strings.TrimSpace(secret) == "" {
		return envauth.GitCredentialValue{}, false
	}
	value.EnvKey, value.Secret = row.EnvKey, secret
	if row.Purpose == envauth.CredentialPurposeSSH {
		value.KnownHosts = row.KnownHosts
	}
	if login, ok := row.Metadata["githubLogin"].(string); ok {
		value.Login = strings.TrimSpace(login)
	}
	return value, true
}

func isCodexCredential(provider, envKey string) bool {
	if strings.EqualFold(strings.TrimSpace(provider), "codex") {
		return true
	}
	return strings.TrimSpace(envKey) == envauth.EnvCodexAuthFile
}

// ErrKimiCodeAPIKeyOnly rejects an OAuth login file pasted into the Kimi Code key.
func rejectKimiCodeLoginValue(toolID, provider, envKey, value string) error {
	if toolID != string(clicatalog.BackendKimiCode) && !strings.EqualFold(strings.TrimSpace(provider), "kimi_code") && strings.TrimSpace(envKey) != envauth.EnvKimiCodeAPIKey {
		return nil
	}
	if looksLikeOAuthLoginFile(value) {
		return ErrKimiCodeAPIKeyOnly
	}
	return nil
}

func looksLikeOAuthLoginFile(value string) bool {
	value = strings.TrimSpace(value)
	if value == "" || !strings.HasPrefix(value, "{") {
		return false
	}
	var doc any
	if json.Unmarshal([]byte(value), &doc) != nil {
		return false
	}
	return jsonHasTokenKey(doc)
}

func jsonHasTokenKey(value any) bool {
	switch item := value.(type) {
	case map[string]any:
		if _, ok := item["access_token"]; ok {
			return true
		}
		if _, ok := item["refresh_token"]; ok {
			return true
		}
		for _, child := range item {
			if jsonHasTokenKey(child) {
				return true
			}
		}
	case []any:
		return slices.ContainsFunc(item, jsonHasTokenKey)
	}
	return false
}

func rejectCodexLoginValue(provider, envKey, value string) error {
	if !isCodexCredential(provider, envKey) {
		return nil
	}
	return codexoauth.ValidateLoginFile(value)
}

// CredentialEnvKeys returns the environment keys bound by active installation
// credentials that carry a value. Callers use this set
// to prevent a per-session environment snapshot from shadowing an installation
// credential binding. Cleared credentials do not block Run env values.
// The values themselves are intentionally not resolved here.
func (s *CredentialService) CredentialEnvKeys() map[string]struct{} {
	rows, err := s.rows.ListEnabled()
	if err != nil {
		return nil
	}
	out := make(map[string]struct{})
	for _, row := range rows {
		if strings.TrimSpace(row.ValueEnc) == "" {
			continue
		}
		if credentialEnvRow(row) {
			out[strings.TrimSpace(row.EnvKey)] = struct{}{}
		}

	}
	return out
}

// ResolveReferences returns credential-id substitutions for MCP templates.
func (s *CredentialService) ResolveReferences() map[string]string {
	rows, err := s.rows.ListEnabled()
	if err != nil {
		return nil
	}
	out := map[string]string{}
	for _, row := range rows {
		if !currentCredential(row) {
			continue
		}
		switch row.Type {
		case envauth.CredentialTypeAI, envauth.CredentialTypeGit, envauth.CredentialTypeSSH, envauth.CredentialTypeMCP, envauth.CredentialTypeCustom:
		default:
			continue
		}
		v, err := crypto.Decrypt(row.ValueEnc)
		if err == nil && v != "" {
			out["credential:"+row.ID] = v
		}
	}
	return out
}

// ModelCredential loads the stored credential without using the plaintext.
func (s *CredentialService) ModelCredential(ctx context.Context, id, expectedTool string) (api.ModelCredential, error) {
	row, err := s.rows.Get(ctx, id)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return api.ModelCredential{}, ErrCredentialNotFound
		}
		return api.ModelCredential{}, err
	}
	purpose, _, tool, kind := credentialDomain(row)
	return api.ModelCredential{
		ID: row.ID, Current: currentCredential(row),
		Purpose: envauth.CredentialPurpose(purpose), MatchesTool: tool == expectedTool, SecretKind: envauth.CredentialSecretKind(kind),
		Enabled: row.Enabled, RevokedAt: row.RevokedAt, SecretRevision: row.SecretRevision,
		HasSecret: row.ValueEnc != "", HasNonBlankSecret: strings.TrimSpace(row.ValueEnc) != "",
		DecryptSecret: func() (string, error) { return crypto.Decrypt(row.ValueEnc) },
	}, nil
}
