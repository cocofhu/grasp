package services

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/cocofhu/grasp/internal/apperr"
	"github.com/cocofhu/grasp/internal/crypto"
	"github.com/cocofhu/grasp/internal/envauth"
	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/runtime"
	"github.com/google/uuid"
	"github.com/rs/zerolog/log"
	"gorm.io/gorm"
)

const (
	gitCredentialProviderAliasGitHub       = "github"
	gitCredentialProviderAliasGh           = "gh"
	gitCredentialProviderAliasGitlab       = "gitlab"
	gitCredentialProviderAliasGlab         = "glab"
	claudeCredentialProviderAliasClaude    = "claude"
	claudeCredentialProviderAliasAnthropic = "anthropic"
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

// CredentialInput is the write shape used by the credential API.
// Value is optional on update: an omitted/blank value keeps the current secret
// unless Clear is true. The service never returns Value.
type CredentialInput struct {
	Purpose    models.CredentialPurpose    `json:"purpose"`
	Issuer     string                      `json:"issuer"`
	ToolID     string                      `json:"toolId"`
	SecretKind models.CredentialSecretKind `json:"secretKind"`
	Host       string                      `json:"host"`
	Type       models.CredentialType       `json:"type"`
	Provider   string                      `json:"provider"`
	Name       string                      `json:"name"`
	Target     string                      `json:"target"`
	TargetType string                      `json:"targetType"`
	TargetID   string                      `json:"targetId"`
	EnvKey     string                      `json:"envKey"`
	Value      string                      `json:"value"`
	Metadata   map[string]any              `json:"metadata"`
	Enabled    *bool                       `json:"enabled"`
	Clear      bool                        `json:"clear"`
	// KnownHosts is accepted only for purpose=ssh. Nil keeps the stored text;
	// an empty string clears it.
	KnownHosts *string `json:"knownHosts"`
}

// CredentialView is safe for API/UI use. Masked is derived from the
// encrypted value and never contains any plaintext.
type CredentialView struct {
	Purpose        models.CredentialPurpose `json:"purpose,omitempty"`
	Issuer         string                   `json:"issuer,omitempty"`
	ToolID         string                   `json:"toolId,omitempty"`
	SecretKind     string                   `json:"secretKind,omitempty"`
	Host           string                   `json:"host,omitempty"`
	SecretRevision uint64                   `json:"secretRevision"`
	ID             string                   `json:"id"`
	Type           string                   `json:"type"`
	Provider       string                   `json:"provider,omitempty"`
	Name           string                   `json:"name"`
	Target         string                   `json:"target,omitempty"`
	TargetType     string                   `json:"targetType,omitempty"`
	TargetID       string                   `json:"targetId,omitempty"`
	EnvKey         string                   `json:"envKey,omitempty"`
	KnownHosts     string                   `json:"knownHosts,omitempty"`
	Masked         string                   `json:"masked,omitempty"`
	Source         string                   `json:"source,omitempty"`
	Configured     bool                     `json:"configured"`
	Enabled        bool                     `json:"enabled"`
	RevokedAt      *time.Time               `json:"revokedAt,omitempty"`
	Metadata       map[string]any           `json:"metadata,omitempty"`
	CreatedAt      time.Time                `json:"createdAt"`
	UpdatedAt      time.Time                `json:"updatedAt"`
	CodexLogin     *CodexLoginInfo          `json:"codexLogin,omitempty"`
}

var (
	ErrCredentialNotFound   = errors.New("credential not found")
	ErrCredentialType       = errors.New("credential type is required")
	ErrCredentialName       = errors.New("credential name is required")
	ErrCredentialTarget     = errors.New("custom credential target is required")
	ErrCredentialEnvKey     = errors.New("credential env key must be a valid identifier and not a platform-reserved key")
	ErrCredentialAliasTaken = errors.New("credential alias already exists for this kind")
	ErrCredentialPurpose    = errors.New("invalid credential purpose, tool or secret kind")
	ErrCredentialKnownHosts = errors.New("SSH known hosts must not contain NUL characters")
)

// CredentialAliasTakenError is returned when a new alias matches another
// credential of the same kind. Alias is the existing display name.
type CredentialAliasTakenError struct{ Alias string }

func (e *CredentialAliasTakenError) Error() string { return ErrCredentialAliasTaken.Error() }
func (e *CredentialAliasTakenError) Unwrap() error { return ErrCredentialAliasTaken }

// CredentialService persists encrypted workspace credentials and resolves
// UI values for runtime injection.
type CredentialService struct {
	db          *gorm.DB
	codexHooks  CodexLoginHooks
	githubLogin func(ctx context.Context, token string) string
}

func NewCredentialService(db *gorm.DB) *CredentialService {
	return &CredentialService{db: db}
}

const githubLoginLookupTimeout = 5 * time.Second

// SetGitHubLoginLookup records the account of manually entered github.com
// tokens. Other hosts are never queried, so a configured host cannot direct a
// server-side request.
func (s *CredentialService) SetGitHubLoginLookup(lookup func(ctx context.Context, token string) string) {
	s.githubLogin = lookup
}

// githubLoginMetadata is best-effort: a failed lookup still saves the token.
func (s *CredentialService) githubLoginMetadata(envKey, host, token string) map[string]any {
	token = strings.TrimSpace(token)
	if s.githubLogin == nil || envKey != envauth.EnvGitHubToken || host != GitHubDeviceHost || token == "" {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), githubLoginLookupTimeout)
	defer cancel()
	if login := strings.TrimSpace(s.githubLogin(ctx, token)); login != "" {
		return map[string]any{"githubLogin": login}
	}
	return nil
}

// githubLoginOnce remembers the lookup, including a failure, so update
// conflict retries do not query GitHub again.
func (s *CredentialService) githubLoginOnce(token string) func(envKey, host string) map[string]any {
	var (
		looked   bool
		key      string
		metadata map[string]any
	)
	return func(envKey, host string) map[string]any {
		if k := envKey + "\x00" + host; !looked || k != key {
			looked, key, metadata = true, k, s.githubLoginMetadata(envKey, host, token)
		}
		return metadata
	}
}

// validCredentialType lists the types stored in Credential. Workflow keys are
// a read-only adapter view over their own service and cannot be created here.
func validCredentialType(t models.CredentialType) bool {
	switch models.CredentialType(strings.ToLower(strings.TrimSpace(string(t)))) {
	case models.CredentialTypeAI, models.CredentialTypeGit, models.CredentialTypeSSH, models.CredentialTypeMCP, models.CredentialTypeCustom:
		return true
	default:
		return false
	}
}

func defaultCredentialEnvKey(in CredentialInput) string {
	t := models.CredentialType(strings.ToLower(strings.TrimSpace(string(in.Type))))
	p := strings.ToLower(strings.TrimSpace(in.Provider))
	switch t {
	case models.CredentialTypeAI:
		switch p {
		case string(models.AcpBackendCursor):
			return envauth.EnvCursorAPIKey
		case claudeCredentialProviderAliasClaude, string(models.AcpBackendClaudeCode), claudeCredentialProviderAliasAnthropic:
			return envauth.EnvClaudeAPIKey
		case string(models.AcpBackendCodeBuddy):
			return envauth.EnvCodeBuddyAPIKey
		case string(models.AcpBackendTrae):
			return envauth.EnvTraeAPIKey
		case string(models.AcpBackendCodex):
			return envauth.EnvCodexAuthFile
		case string(models.AcpBackendOpenCode):
			return envauth.EnvOpenCodeAPIKey
		case string(models.AcpBackendDeepSeekHarness):
			return envauth.EnvDeepSeekAPIKey
		case string(models.AcpBackendKimiCode):
			return envauth.EnvKimiCodeAPIKey
		}
	case models.CredentialTypeGit:
		switch p {
		case gitCredentialProviderAliasGitHub, gitCredentialProviderAliasGh:
			return envauth.EnvGitHubToken
		case gitCredentialProviderAliasGitlab, gitCredentialProviderAliasGlab:
			return envauth.EnvGitLabToken
		}
	case models.CredentialTypeSSH:
		return envauth.EnvGitSSHPrivateKey
	} //exhaustive:ignore Only these credential types can supply a built-in environment key.
	return ""
}

// normalizeKnownHosts validates the optional known_hosts text of an SSH key.
// Line endings become LF and surrounding blank space is dropped; lines are kept.
func normalizeKnownHosts(purpose models.CredentialPurpose, raw *string) (string, error) {
	if purpose != models.CredentialPurposeSSH {
		return "", ErrCredentialPurpose
	}
	if strings.ContainsRune(*raw, 0) {
		return "", ErrCredentialKnownHosts
	}
	return strings.TrimSpace(strings.ReplaceAll(*raw, "\r\n", "\n")), nil
}

func credentialView(row models.Credential) CredentialView {
	return CredentialView{
		Purpose: row.Purpose, Issuer: row.Issuer, ToolID: row.ToolID, SecretKind: string(row.SecretKind), Host: row.Host, SecretRevision: row.SecretRevision,
		ID: row.ID, Type: string(row.Type), Provider: row.Provider,
		Name: row.Name, Target: row.Target, TargetID: row.Target, EnvKey: row.EnvKey, KnownHosts: row.KnownHosts,
		Masked: func() string {
			if strings.TrimSpace(row.ValueEnc) == "" {
				return ""
			}
			return "••••••••"
		}(), Source: string(CredentialViewSourceWorkspace), Configured: strings.TrimSpace(row.ValueEnc) != "",
		Enabled: row.Enabled, RevokedAt: row.RevokedAt, Metadata: row.Metadata,
		CreatedAt: row.CreatedAt, UpdatedAt: row.UpdatedAt,
	}
}

func (s *CredentialService) List() ([]CredentialView, error) {
	var rows []models.Credential
	if err := s.db.Order("created_at desc").Find(&rows).Error; err != nil {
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
	return s.create(in, nil)
}

func (s *CredentialService) create(in CredentialInput, metadata map[string]any) (CredentialView, error) {
	if err := normalizeCredentialDomainInput(&in); err != nil {
		return CredentialView{}, err
	}
	in.Type = models.CredentialType(strings.ToLower(strings.TrimSpace(string(in.Type))))
	in.Provider = strings.TrimSpace(in.Provider)
	in.Name = strings.TrimSpace(in.Name)
	in.EnvKey = strings.TrimSpace(in.EnvKey)
	if in.Type == models.CredentialTypeUnset || !validCredentialType(in.Type) {
		return CredentialView{}, ErrCredentialType
	}
	if in.Name == "" {
		return CredentialView{}, ErrCredentialName
	}
	if in.EnvKey == "" && in.Purpose != models.CredentialPurposeModelAPI {
		in.EnvKey = defaultCredentialEnvKey(in)
	}
	if !validCredentialEnvKey(in.EnvKey) {
		return CredentialView{}, ErrCredentialEnvKey
	}
	if in.Purpose == models.CredentialPurposeCustom || in.Purpose == models.CredentialPurposeMCP {
		if envauth.IsSecretEnvKey(in.EnvKey) || runtime.IsGitAuthorizationEnvKey(in.EnvKey) {
			return CredentialView{}, ErrCredentialEnvKey
		}
	} else if in.Purpose != models.CredentialPurposeModelAPI && in.EnvKey != defaultCredentialEnvKey(in) {
		return CredentialView{}, ErrCredentialEnvKey
	}
	if in.Type == models.CredentialTypeCustom && strings.TrimSpace(in.EnvKey) == "" && strings.TrimSpace(in.Target) == "" && strings.TrimSpace(in.TargetID) == "" {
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
	taken, ok, err := s.credentialAliasTaken(in.EnvKey, in.Name, "")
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
	if metadata == nil && in.Purpose == models.CredentialPurposeGit {
		metadata = s.githubLoginMetadata(in.EnvKey, in.Host, in.Value)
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
	row := models.Credential{ID: "cred-" + uuid.NewString()[:12],
		Purpose: in.Purpose, Issuer: in.Issuer, ToolID: in.ToolID, SecretKind: in.SecretKind, Host: in.Host, SecretRevision: 1,
		Type: in.Type, Provider: in.Provider, Name: in.Name, Target: target,
		EnvKey: in.EnvKey, ValueEnc: enc, KnownHosts: knownHosts, Metadata: metadata,
		Enabled: in.Enabled == nil || *in.Enabled, CreatedAt: now, UpdatedAt: now}
	if err := s.db.Create(&row).Error; err != nil {
		return CredentialView{}, err
	}
	s.notifyCodexLogin(row, true)
	return credentialView(row), nil
}

// Update edits metadata and optionally rotates/clears the secret. A rotated
// or cleared secret drops sign-in metadata (e.g. the GitHub account), which
// described the previous secret; a rotated github.com token is looked up again.
func (s *CredentialService) Update(id string, in CredentialInput) (CredentialView, error) {
	return s.update(id, in, nil)
}

func (s *CredentialService) update(id string, in CredentialInput, metadata map[string]any) (CredentialView, error) {
	// A renewal can rotate the secret after this request reads it. Rebuild the
	// edit from the current row on conflict instead of restoring the old login.
	githubLogin := s.githubLoginOnce(in.Value)
	for range 5 {
		view, err := s.updateOnce(id, in, metadata, githubLogin)
		if !errors.Is(err, errCredentialUpdateConflict) {
			return view, err
		}
	}
	return CredentialView{}, errCredentialUpdateConflict
}

var errCredentialUpdateConflict = errors.New("credential changed during update; please retry")

func (s *CredentialService) updateOnce(id string, in CredentialInput, metadata map[string]any, githubLogin func(envKey, host string) map[string]any) (CredentialView, error) {
	var row models.Credential
	if err := s.db.Where("id = ?", strings.TrimSpace(id)).First(&row).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return CredentialView{}, ErrCredentialNotFound
		}
		return CredentialView{}, err
	}
	if !currentCredential(row) {
		return CredentialView{}, ErrCredentialNotFound
	}
	previousValue, previousRevision := row.ValueEnc, row.SecretRevision
	if in.Purpose != models.CredentialPurposeUnset || row.Purpose != models.CredentialPurposeUnset {
		if in.Purpose != models.CredentialPurposeUnset && in.Purpose != row.Purpose {
			return CredentialView{}, ErrCredentialPurpose
		}
		if in.Purpose == models.CredentialPurposeUnset {
			in.Purpose = row.Purpose
		}
		if in.Issuer == "" {
			in.Issuer = row.Issuer
		}
		if in.ToolID == "" {
			in.ToolID = row.ToolID
		}
		if in.SecretKind == models.CredentialSecretKindUnset {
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
		if err := normalizeCredentialDomainInput(&in); err != nil {
			return CredentialView{}, err
		}
		row.Purpose, row.Issuer, row.ToolID, row.SecretKind, row.Host = in.Purpose, in.Issuer, in.ToolID, in.SecretKind, in.Host
	}
	if v := strings.TrimSpace(string(in.Type)); v != "" {
		credentialType := models.CredentialType(strings.ToLower(v))
		if !validCredentialType(credentialType) {
			return CredentialView{}, ErrCredentialType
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
		return CredentialView{}, ErrCredentialEnvKey
	}
	if row.Purpose == models.CredentialPurposeCustom || row.Purpose == models.CredentialPurposeMCP {
		if envauth.IsSecretEnvKey(row.EnvKey) || runtime.IsGitAuthorizationEnvKey(row.EnvKey) {
			return CredentialView{}, ErrCredentialEnvKey
		}
	} else if row.Purpose != models.CredentialPurposeModelAPI && row.EnvKey != defaultCredentialEnvKey(CredentialInput{Type: row.Type, Provider: row.Provider, SecretKind: row.SecretKind}) {
		return CredentialView{}, ErrCredentialEnvKey
	}
	if nameChanged {
		taken, ok, err := s.credentialAliasTaken(row.EnvKey, row.Name, row.ID)
		if err != nil {
			return CredentialView{}, err
		}
		if ok {
			return CredentialView{}, &CredentialAliasTakenError{Alias: taken}
		}
	}
	if in.Enabled != nil {
		row.Enabled = *in.Enabled
	}
	if row.Type == models.CredentialTypeCustom && strings.TrimSpace(row.EnvKey) == "" && strings.TrimSpace(row.Target) == "" {
		return CredentialView{}, ErrCredentialTarget
	}
	knownHostsChanged := false
	if in.KnownHosts != nil {
		knownHosts, err := normalizeKnownHosts(row.Purpose, in.KnownHosts)
		if err != nil {
			return CredentialView{}, err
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
			return CredentialView{}, err
		}
		if err := rejectKimiCodeLoginValue(row.ToolID, row.Provider, row.EnvKey, in.Value); err != nil {
			return CredentialView{}, err
		}
	}
	revision := row.SecretRevision
	if in.Clear {
		row.ValueEnc = ""
		row.SecretRevision = nextSecretRevision(row.SecretRevision)
		row.Metadata = metadata
	} else if strings.TrimSpace(in.Value) != "" {
		if metadata == nil && row.Purpose == models.CredentialPurposeGit {
			metadata = githubLogin(row.EnvKey, row.Host)
		}
		enc, err := crypto.Encrypt(in.Value)
		if err != nil {
			return CredentialView{}, fmt.Errorf("encrypt credential: %w", err)
		}
		row.ValueEnc = enc
		row.SecretRevision = nextSecretRevision(row.SecretRevision)
		row.Metadata = metadata
	} else if knownHostsChanged {
		row.SecretRevision = nextSecretRevision(row.SecretRevision)
	}
	row.UpdatedAt = time.Now()
	result := s.db.Model(&models.Credential{}).
		Where("id = ? AND value_enc = ? AND secret_revision = ?", row.ID, previousValue, previousRevision).
		Select("*").Omit("id", "created_at").Updates(&row)
	if result.Error != nil {
		return CredentialView{}, result.Error
	}
	if result.RowsAffected == 0 {
		return CredentialView{}, errCredentialUpdateConflict
	}
	s.notifyCodexLogin(row, row.SecretRevision != revision)
	return credentialView(row), nil
}

func (s *CredentialService) Revoke(id string) error {
	if _, err := s.Get(id); err != nil {
		return err
	}
	now := time.Now()
	res := s.db.Model(&models.Credential{}).Where("id = ?", id).
		Updates(map[string]any{"revoked_at": now, "enabled": false, "updated_at": now, "secret_revision": gorm.Expr("secret_revision + 1")})
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		return ErrCredentialNotFound
	}
	s.forgetCodexLogin(id)
	return nil
}

// Clear removes the secret from an explicitly created credential. Its current
// metadata remains editable; no replacement row or default slot is created.
func (s *CredentialService) Clear(id string) error {
	id = strings.TrimSpace(id)
	var row models.Credential
	if err := s.db.Where("id = ?", id).First(&row).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return ErrCredentialNotFound
		}
		return err
	}
	if !currentCredential(row) {
		return ErrCredentialNotFound
	}
	result := s.db.Model(&models.Credential{}).Where("id = ?", id).Updates(map[string]any{
		"value_enc": "", "metadata": nil, "secret_revision": gorm.Expr("secret_revision + 1"),
		"revoked_at": nil, "enabled": true, "updated_at": time.Now(),
	})
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected == 0 {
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
	err := s.db.Transaction(func(tx *gorm.DB) error {
		var row models.Credential
		if err := tx.Where("id = ?", id).First(&row).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return ErrCredentialNotFound
			}
			return err
		}
		if !currentCredential(row) {
			return ErrCredentialNotFound
		}
		if purpose, _, _, _ := credentialDomain(row); purpose == string(models.CredentialPurposeModelAPI) {
			if err := tx.Where("credential_id = ?", id).Delete(&models.ModelConnection{}).Error; err != nil {
				return err
			}
		}
		res := tx.Delete(&models.Credential{}, "id = ?", id)
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected == 0 {
			return ErrCredentialNotFound
		}
		return nil
	})
	if err == nil {
		s.forgetCodexLogin(id)
	}
	return err
}

// Get returns one credential view. The secret is never included.
func (s *CredentialService) Get(id string) (CredentialView, error) {
	var row models.Credential
	if err := s.db.Where("id = ?", strings.TrimSpace(id)).First(&row).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return CredentialView{}, ErrCredentialNotFound
		}
		return CredentialView{}, err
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
func (s *CredentialService) credentialAliasTaken(envKey, name, exceptID string) (string, bool, error) {
	envKey = strings.TrimSpace(envKey)
	want := credentialAliasKey(name)
	if envKey == "" || want == "" {
		return "", false, nil
	}
	var rows []models.Credential
	if err := s.db.Where("env_key = ?", envKey).Find(&rows).Error; err != nil {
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

func credentialEnvRow(row models.Credential) bool {
	if !currentCredential(row) || row.Purpose != models.CredentialPurposeMCP && row.Purpose != models.CredentialPurposeCustom {
		return false
	}
	if row.Type != models.CredentialTypeMCP && row.Type != models.CredentialTypeCustom {
		return false
	}
	key := strings.TrimSpace(row.EnvKey)
	return key != "" && !envauth.IsSecretEnvKey(key) && !runtime.IsGitAuthorizationEnvKey(key) && !envauth.IsPlatformReservedEnvKey(key)
}

// ResolveSelectedValue returns one credential's env key and plaintext.
// An unknown, cleared, or empty secret returns ok=false and never substitutes
// another row of the same kind.
func (s *CredentialService) ResolveSelectedValue(credentialID string) (string, string, bool) {
	credentialID = strings.TrimSpace(credentialID)
	if s == nil || s.db == nil || credentialID == "" {
		return "", "", false
	}
	var row models.Credential
	err := s.db.Where("id = ? AND enabled = ? AND revoked_at IS NULL", credentialID, true).First(&row).Error
	if err != nil || !currentCredential(row) || strings.TrimSpace(row.ValueEnc) == "" {
		return "", "", false
	}
	dec, err := crypto.Decrypt(row.ValueEnc)
	if err != nil || strings.TrimSpace(dec) == "" {
		log.Warn().Err(err).Str("credential", row.ID).Msg("skip undecryptable workspace credential")
		return "", "", false
	}
	return strings.TrimSpace(row.EnvKey), dec, true
}

// ResolveGitValue reads the secret, host and SSH known_hosts together. A host is never inferred
// from the Agent's scope or the repository that happened to request the token.
func (s *CredentialService) ResolveGitValue(id string) (runtime.GitCredentialValue, bool) {
	var value runtime.GitCredentialValue
	if s == nil || s.db == nil || strings.TrimSpace(id) == "" {
		return value, false
	}
	var row models.Credential
	if err := s.db.Where("id = ? AND enabled = ? AND revoked_at IS NULL", strings.TrimSpace(id), true).First(&row).Error; err != nil || !currentCredential(row) || row.ValueEnc == "" || row.Purpose != models.CredentialPurposeGit && row.Purpose != models.CredentialPurposeSSH {
		return value, false
	}
	if row.Purpose == models.CredentialPurposeGit {
		var err error
		value.Host, err = models.NormalizeGitCredentialHost(row.Provider, row.Host)
		if err != nil {
			return runtime.GitCredentialValue{}, false
		}
	}
	secret, err := crypto.Decrypt(row.ValueEnc)
	if err != nil || strings.TrimSpace(secret) == "" {
		return runtime.GitCredentialValue{}, false
	}
	value.EnvKey, value.Secret = row.EnvKey, secret
	if row.Purpose == models.CredentialPurposeSSH {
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
var ErrKimiCodeAPIKeyOnly = apperr.New(http.StatusBadRequest, apperr.KimiCodeAPIKeyOnly, "only a Kimi Code subscription API key is accepted here", nil)

func rejectKimiCodeLoginValue(toolID, provider, envKey, value string) error {
	if toolID != string(models.AcpBackendKimiCode) && !strings.EqualFold(strings.TrimSpace(provider), "kimi_code") && strings.TrimSpace(envKey) != envauth.EnvKimiCodeAPIKey {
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
		for _, child := range item {
			if jsonHasTokenKey(child) {
				return true
			}
		}
	}
	return false
}

func rejectCodexLoginValue(provider, envKey, value string) error {
	if !isCodexCredential(provider, envKey) {
		return nil
	}
	return runtime.ValidateCodexLoginFile(value)
}

// CredentialEnvKeys returns the environment keys bound by active workspace
// credentials that carry a value. Callers use this set
// to prevent a per-run environment snapshot from shadowing a workspace
// credential binding. Cleared credentials do not block Run env values.
// The values themselves are intentionally not resolved here.
func (s *CredentialService) CredentialEnvKeys() map[string]struct{} {
	var rows []models.Credential
	if s.db.Where("enabled = ? AND revoked_at IS NULL", true).Find(&rows).Error != nil {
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
	var rows []models.Credential
	if s.db.Where("enabled = ? AND revoked_at IS NULL", true).Find(&rows).Error != nil {
		return nil
	}
	out := map[string]string{}
	for _, row := range rows {
		if !currentCredential(row) {
			continue
		}
		switch row.Type {
		case models.CredentialTypeAI, models.CredentialTypeGit, models.CredentialTypeSSH, models.CredentialTypeMCP, models.CredentialTypeCustom:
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
