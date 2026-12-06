package services

import (
	"encoding/base32"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/cocofhu/grasp/internal/crypto"
	"github.com/cocofhu/grasp/internal/envauth"
	"github.com/cocofhu/grasp/internal/lang"
	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/prompts"
	"github.com/cocofhu/grasp/internal/textutil"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

// Agent credential scopes.
const (
	AgentCredentialScopeWorkspace = "workspace"
	AgentCredentialScopePersonal  = "personal"
)

const (
	agentCredentialNameRunes = 100
	agentCredentialNoteRunes = 2000
	agentCredentialFileBytes = 256 << 10
	agentCredentialKeyBytes  = 64 << 10
	// agentSecretFieldsKey lists the secret fields that hold a value.
	agentSecretFieldsKey = "secretFields"
)

// ErrAgentCredentialInput wraps every invalid Agent credential field.
var ErrAgentCredentialInput = errors.New("invalid agent credential")

// AgentCredentialFieldError names the field that failed validation.
type AgentCredentialFieldError struct {
	Field  string
	Reason prompts.Key
}

func (e *AgentCredentialFieldError) Error() string {
	return fmt.Sprintf("%s: %s", e.Field, prompts.Text(lang.EN, e.Reason, nil))
}

func (e *AgentCredentialFieldError) Unwrap() error { return ErrAgentCredentialInput }

func fieldErr(field string, reason prompts.Key) error {
	return &AgentCredentialFieldError{Field: field, Reason: reason}
}

type agentField struct {
	name     string
	required bool
}

type agentCredentialSpec struct {
	public []agentField
	secret []agentField
}

var agentCredentialSpecs = map[string]agentCredentialSpec{
	models.AgentCredentialLogin: {
		public: []agentField{{"url", true}, {"username", true}},
		secret: []agentField{{"password", true}, {"totpSecret", false}},
	},
	models.AgentCredentialAPIKey: {
		public: []agentField{{"envKey", true}, {"hosts", false}},
		secret: []agentField{{"value", true}},
	},
	models.AgentCredentialFile: {
		public: []agentField{{"path", true}},
		secret: []agentField{{"content", true}},
	},
	models.AgentCredentialSSH: {
		public: []agentField{{"host", true}, {"port", false}, {"user", true}, {"knownHosts", false}},
		secret: []agentField{{"privateKey", true}, {"passphrase", false}},
	},
}

func validAgentCredentialKind(kind string) bool {
	_, ok := agentCredentialSpecs[kind]
	return ok
}

var (
	agentHostPattern     = regexp.MustCompile(`^(?:[A-Za-z0-9](?:[A-Za-z0-9-]{0,61}[A-Za-z0-9])?)(?:\.[A-Za-z0-9](?:[A-Za-z0-9-]{0,61}[A-Za-z0-9])?)*$`)
	agentIPv6Pattern     = regexp.MustCompile(`^[0-9A-Fa-f:.]+$`)
	agentSSHUserPattern  = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_.-]{0,31}$`)
	agentPathSegPattern  = regexp.MustCompile(`^[A-Za-z0-9._@+-]+$`)
	agentCredentialIDPat = regexp.MustCompile(`^cred-[a-z0-9-]{1,40}$`)
)

// agentFileReservedRoots are home entries an Agent credential file may not
// replace: the workspace (archived with the session), the platform's own
// credential directory, and ~/.ssh, which SSH credentials manage.
var agentFileReservedRoots = map[string]bool{"workspace": true, ".grasp": true, ".ssh": true}

// normalizeAgentFilePath accepts "~/a/b" with plain segments and returns it unchanged.
func normalizeAgentFilePath(raw string) (string, error) {
	p := strings.TrimSpace(raw)
	rest, ok := strings.CutPrefix(p, "~/")
	if !ok || rest == "" || len(p) > 255 {
		return "", fieldErr("path", prompts.CredentialPathHome)
	}
	segs := strings.Split(rest, "/")
	for _, seg := range segs {
		if seg == "." || seg == ".." || !agentPathSegPattern.MatchString(seg) {
			return "", fieldErr("path", prompts.CredentialPathSegments)
		}
	}
	if agentFileReservedRoots[segs[0]] {
		return "", fieldErr("path", prompts.CredentialPathReserved)
	}
	if strings.HasSuffix(p, ".grasp-bak") {
		return "", fieldErr("path", prompts.CredentialPathBackup)
	}
	return p, nil
}

func noControl(s string) bool {
	for _, r := range s {
		if unicode.IsControl(r) {
			return false
		}
	}
	return true
}

func normalizeAgentHost(raw string) (string, bool) {
	h := strings.TrimSpace(raw)
	if h == "" || len(h) > 253 {
		return "", false
	}
	if agentHostPattern.MatchString(h) {
		return h, true
	}
	if strings.Contains(h, ":") && agentIPv6Pattern.MatchString(strings.Trim(h, "[]")) {
		return strings.Trim(h, "[]"), true
	}
	return "", false
}

// normalizeAgentPublic validates the non-secret fields of kind.
func normalizeAgentPublic(kind string, in map[string]string) (map[string]any, error) {
	spec := agentCredentialSpecs[kind]
	allowed := map[string]bool{}
	for _, f := range spec.public {
		allowed[f.name] = true
	}
	for key := range in {
		if !allowed[key] {
			return nil, fieldErr(key, prompts.CredentialFieldUnsupported)
		}
	}
	out := map[string]any{}
	for _, f := range spec.public {
		raw := in[f.name]
		v := strings.TrimSpace(raw)
		if v == "" {
			if f.required {
				return nil, fieldErr(f.name, prompts.CredentialFieldRequired)
			}
			continue
		}
		switch f.name {
		case "url":
			u, err := url.Parse(v)
			if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || len(v) > 2048 {
				return nil, fieldErr(f.name, prompts.CredentialLoginURL)
			}
		case "username":
			if utf8.RuneCountInString(v) > 256 || !noControl(v) {
				return nil, fieldErr(f.name, prompts.CredentialUsernameInvalid)
			}
		case "envKey":
			if !credentialEnvKeyPattern.MatchString(v) || envauth.IsPlatformReservedEnvKey(v) {
				return nil, fieldErr(f.name, prompts.CredentialEnvKeyInvalid)
			}
		case "hosts":
			var hosts []string
			for _, h := range strings.FieldsFunc(v, func(r rune) bool { return r == ',' || unicode.IsSpace(r) }) {
				host, ok := normalizeAgentHost(h)
				if !ok {
					return nil, fieldErr(f.name, prompts.CredentialHostsInvalid)
				}
				hosts = append(hosts, host)
			}
			if len(hosts) > 20 {
				return nil, fieldErr(f.name, prompts.CredentialHostsLimit)
			}
			v = strings.Join(hosts, ", ")
		case "path":
			p, err := normalizeAgentFilePath(v)
			if err != nil {
				return nil, err
			}
			v = p
		case "host":
			host, ok := normalizeAgentHost(v)
			if !ok {
				return nil, fieldErr(f.name, prompts.CredentialHostInvalid)
			}
			v = host
		case "port":
			n, err := strconv.Atoi(v)
			if err != nil || n < 1 || n > 65535 {
				return nil, fieldErr(f.name, prompts.CredentialPortInvalid)
			}
			v = strconv.Itoa(n)
		case "user":
			if !agentSSHUserPattern.MatchString(v) {
				return nil, fieldErr(f.name, prompts.CredentialSSHUserInvalid)
			}
		case "knownHosts":
			if strings.ContainsRune(raw, 0) || len(raw) > agentCredentialKeyBytes {
				return nil, fieldErr(f.name, prompts.CredentialKnownHostsInvalid)
			}
			v = strings.TrimSpace(strings.ReplaceAll(raw, "\r\n", "\n"))
		}
		out[f.name] = v
	}
	return out, nil
}

// normalizeTOTPSecret accepts a base32 seed with spaces or an otpauth:// URI.
func normalizeTOTPSecret(raw string) (string, error) {
	v := strings.TrimSpace(raw)
	if strings.HasPrefix(strings.ToLower(v), "otpauth://") {
		u, err := url.Parse(v)
		if err != nil {
			return "", fieldErr("totpSecret", prompts.CredentialOTPLinkInvalid)
		}
		v = u.Query().Get("secret")
	}
	v = strings.ToUpper(strings.Map(func(r rune) rune {
		if unicode.IsSpace(r) || r == '-' {
			return -1
		}
		return r
	}, v))
	v = strings.TrimRight(v, "=")
	if _, err := base32.StdEncoding.WithPadding(base32.NoPadding).DecodeString(v); err != nil || len(v) < 16 {
		return "", fieldErr("totpSecret", prompts.CredentialOTPSeedInvalid)
	}
	return v, nil
}

// mergeAgentSecrets applies in over current. Blank entries keep the current
// value; clear removes optional ones. It reports whether anything changed.
func mergeAgentSecrets(kind string, current, in map[string]string, clear []string) (map[string]string, bool, error) {
	spec := agentCredentialSpecs[kind]
	fields := map[string]agentField{}
	for _, f := range spec.secret {
		fields[f.name] = f
	}
	out := map[string]string{}
	for k, v := range current {
		if _, ok := fields[k]; ok {
			out[k] = v
		}
	}
	changed := false
	for _, name := range clear {
		f, ok := fields[name]
		if !ok || f.required {
			return nil, false, fieldErr(name, prompts.CredentialClearRequired)
		}
		if _, had := out[name]; had {
			delete(out, name)
			changed = true
		}
	}
	for key, raw := range in {
		f, ok := fields[key]
		if !ok {
			return nil, false, fieldErr(key, prompts.CredentialFieldUnsupported)
		}
		if strings.TrimSpace(raw) == "" {
			continue
		}
		v := raw
		switch f.name {
		case "totpSecret":
			seed, err := normalizeTOTPSecret(raw)
			if err != nil {
				return nil, false, err
			}
			v = seed
		case "privateKey":
			v = strings.TrimSpace(strings.ReplaceAll(raw, "\r\n", "\n")) + "\n"
			if !strings.Contains(v, "PRIVATE KEY") || len(v) > agentCredentialKeyBytes {
				return nil, false, fieldErr(f.name, prompts.CredentialPrivateKeyFormat)
			}
		case "content":
			if len(raw) > agentCredentialFileBytes || strings.ContainsRune(raw, 0) {
				return nil, false, fieldErr(f.name, prompts.CredentialFileSize)
			}
		case "value", "password", "passphrase":
			if len(raw) > agentCredentialKeyBytes || strings.ContainsRune(raw, 0) || strings.ContainsAny(raw, "\r\n") {
				return nil, false, fieldErr(f.name, prompts.CredentialSecretSize)
			}
		}
		if out[key] != v {
			out[key] = v
			changed = true
		}
	}
	for _, f := range spec.secret {
		if f.required && out[f.name] == "" {
			return nil, false, fieldErr(f.name, prompts.CredentialFieldRequired)
		}
	}
	return out, changed, nil
}

func agentSecretFields(secrets map[string]string) []string {
	out := make([]string, 0, len(secrets))
	for k := range secrets {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

func encryptAgentSecrets(secrets map[string]string) (string, error) {
	data, err := json.Marshal(secrets)
	if err != nil {
		return "", err
	}
	enc, err := crypto.Encrypt(string(data))
	if err != nil {
		return "", fmt.Errorf("encrypt credential: %w", err)
	}
	return enc, nil
}

func decryptAgentSecrets(row models.Credential) (map[string]string, error) {
	out := map[string]string{}
	if strings.TrimSpace(row.ValueEnc) == "" {
		return out, nil
	}
	plain, err := crypto.Decrypt(row.ValueEnc)
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal([]byte(plain), &out); err != nil {
		return nil, fmt.Errorf("agent credential payload: %w", err)
	}
	return out, nil
}

func agentPublicFields(row models.Credential) map[string]string {
	out := map[string]string{}
	for _, f := range agentCredentialSpecs[row.SecretKind].public {
		if v, ok := row.Metadata[f.name].(string); ok && v != "" {
			out[f.name] = v
		}
	}
	return out
}

func agentPublicValues(row models.Credential) map[string]any {
	out := map[string]any{}
	for k, v := range agentPublicFields(row) {
		out[k] = v
	}
	return out
}

func agentMetadata(public map[string]any, secrets map[string]string) map[string]any {
	md := map[string]any{}
	for k, v := range public {
		md[k] = v
	}
	md[agentSecretFieldsKey] = agentSecretFields(secrets)
	return md
}

func agentCredentialScope(row models.Credential) string {
	if row.OwnerUserID != "" {
		return AgentCredentialScopePersonal
	}
	return AgentCredentialScopeWorkspace
}

// agentCredentialVisible reports whether viewer may see row. Shared Agent
// credentials and every other purpose are visible to all members.
func agentCredentialVisible(row models.Credential, viewer string) bool {
	return row.OwnerUserID == "" || row.OwnerUserID == viewer
}

func validAgentRow(row models.Credential) bool {
	return row.Type == models.CredentialPurposeAgent && validAgentCredentialKind(row.SecretKind) && row.EnvKey == "" && row.Host == "" &&
		row.BuiltinSlot == "" && row.SecretRevision >= 1 && row.Name != "" && strings.TrimSpace(row.Name) == row.Name
}

func checkAgentName(name string) (string, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return "", ErrCredentialName
	}
	if utf8.RuneCountInString(name) > agentCredentialNameRunes || !noControl(name) {
		return "", fieldErr("name", prompts.CredentialNameInvalid)
	}
	return name, nil
}

func checkAgentNote(note string) (string, error) {
	note = strings.TrimSpace(note)
	if utf8.RuneCountInString(note) > agentCredentialNoteRunes || strings.ContainsRune(note, 0) {
		return "", fieldErr("note", prompts.CredentialNoteInvalid)
	}
	return note, nil
}

// agentAliasTaken reports another Agent credential with the same name in the
// same scope (shared, or the same owner's personal ones).
func (s *CredentialService) agentAliasTaken(owner, name, exceptID string) (string, bool, error) {
	var rows []models.Credential
	if err := s.db.Where("purpose = ? AND owner_user_id = ?", models.CredentialPurposeAgent, owner).Find(&rows).Error; err != nil {
		return "", false, err
	}
	want := credentialAliasKey(name)
	for _, row := range rows {
		if row.ID != exceptID && validAgentRow(row) && credentialAliasKey(row.Name) == want {
			return row.Name, true, nil
		}
	}
	return "", false, nil
}

func (s *CredentialService) createAgent(in CredentialInput) (CredentialView, error) {
	kind := strings.TrimSpace(in.SecretKind)
	if !validAgentCredentialKind(kind) {
		return CredentialView{}, ErrCredentialPurpose
	}
	name, err := checkAgentName(in.Name)
	if err != nil {
		return CredentialView{}, err
	}
	note := ""
	if in.Note != nil {
		if note, err = checkAgentNote(*in.Note); err != nil {
			return CredentialView{}, err
		}
	}
	owner := ""
	switch in.Scope {
	case "", AgentCredentialScopeWorkspace:
	case AgentCredentialScopePersonal:
		if owner = strings.TrimSpace(in.Owner); owner == "" {
			return CredentialView{}, fieldErr("scope", prompts.CredentialPersonalOwner)
		}
	default:
		return CredentialView{}, fieldErr("scope", prompts.CredentialScopeInvalid)
	}
	public, err := normalizeAgentPublic(kind, in.Fields)
	if err != nil {
		return CredentialView{}, err
	}
	secrets, _, err := mergeAgentSecrets(kind, nil, in.Secrets, nil)
	if err != nil {
		return CredentialView{}, err
	}
	if taken, ok, err := s.agentAliasTaken(owner, name, ""); err != nil {
		return CredentialView{}, err
	} else if ok {
		return CredentialView{}, &CredentialAliasTakenError{Alias: taken}
	}
	enc, err := encryptAgentSecrets(secrets)
	if err != nil {
		return CredentialView{}, err
	}
	now := time.Now()
	row := models.Credential{ID: "cred-" + uuid.NewString()[:12], Purpose: models.CredentialPurposeAgent, Type: models.CredentialPurposeAgent,
		SecretKind: kind, SecretRevision: 1, Name: name, Note: note, OwnerUserID: owner, ValueEnc: enc,
		Metadata: agentMetadata(public, secrets), Enabled: in.Enabled == nil || *in.Enabled, CreatedAt: now, UpdatedAt: now}
	if err := s.db.Create(&row).Error; err != nil {
		return CredentialView{}, err
	}
	registerAgentSecretLiterals(row, secrets)
	return credentialView(row), nil
}

func (s *CredentialService) updateAgent(row models.Credential, in CredentialInput) (CredentialView, error) {
	if (in.Purpose != "" && in.Purpose != models.CredentialPurposeAgent) || (in.SecretKind != "" && in.SecretKind != row.SecretKind) {
		return CredentialView{}, ErrCredentialPurpose
	}
	if in.Scope != "" && in.Scope != agentCredentialScope(row) {
		return CredentialView{}, fieldErr("scope", prompts.CredentialScopeFixed)
	}
	previousValue, previousRevision := row.ValueEnc, row.SecretRevision
	if strings.TrimSpace(in.Name) != "" {
		name, err := checkAgentName(in.Name)
		if err != nil {
			return CredentialView{}, err
		}
		if taken, ok, err := s.agentAliasTaken(row.OwnerUserID, name, row.ID); err != nil {
			return CredentialView{}, err
		} else if ok {
			return CredentialView{}, &CredentialAliasTakenError{Alias: taken}
		}
		row.Name = name
	}
	if in.Note != nil {
		note, err := checkAgentNote(*in.Note)
		if err != nil {
			return CredentialView{}, err
		}
		row.Note = note
	}
	current, err := decryptAgentSecrets(row)
	if err != nil {
		return CredentialView{}, err
	}
	secrets, secretsChanged, err := mergeAgentSecrets(row.SecretKind, current, in.Secrets, in.ClearSecrets)
	if err != nil {
		return CredentialView{}, err
	}
	stored := agentPublicFields(row)
	public := agentPublicValues(row)
	fieldsChanged := false
	if in.Fields != nil {
		if public, err = normalizeAgentPublic(row.SecretKind, in.Fields); err != nil {
			return CredentialView{}, err
		}
		for _, f := range agentCredentialSpecs[row.SecretKind].public {
			next, _ := public[f.name].(string)
			fieldsChanged = fieldsChanged || next != stored[f.name]
		}
	}
	enabledChanged := in.Enabled != nil && *in.Enabled != row.Enabled
	if in.Enabled != nil {
		row.Enabled = *in.Enabled
	}
	if row.RevokedAt != nil && in.Enabled == nil && secretsChanged {
		row.RevokedAt, row.Enabled = nil, true
	}
	if secretsChanged {
		if row.ValueEnc, err = encryptAgentSecrets(secrets); err != nil {
			return CredentialView{}, err
		}
	}
	if secretsChanged || fieldsChanged {
		row.SecretRevision = nextSecretRevision(row.SecretRevision)
	}
	row.Metadata = agentMetadata(public, secrets)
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
	registerAgentSecretLiterals(row, secrets)
	if row.SecretRevision != previousRevision || (enabledChanged && !row.Enabled) {
		s.reclaimAgentCredential(row.ID)
	}
	return credentialView(row), nil
}

// registerAgentSecretLiterals masks the credential's values in Agent output.
func registerAgentSecretLiterals(row models.Credential, secrets map[string]string) {
	values := make([]string, 0, len(secrets))
	for _, v := range secrets {
		values = append(values, v)
	}
	textutil.AgentSecretLiterals.Set(row.ID, row.Name, values)
}

// LoadAgentSecretLiterals registers every stored Agent credential value for
// output masking. Call once at startup.
func (s *CredentialService) LoadAgentSecretLiterals() {
	var rows []models.Credential
	if s.db.Where("purpose = ?", models.CredentialPurposeAgent).Find(&rows).Error != nil {
		return
	}
	for _, row := range rows {
		if secrets, err := decryptAgentSecrets(row); err == nil {
			registerAgentSecretLiterals(row, secrets)
		}
	}
}

// SetAgentReclaimer wires how a changed Agent credential is taken back from
// the sandboxes that hold it.
func (s *CredentialService) SetAgentReclaimer(fn func(credentialID string)) { s.agentReclaim = fn }

func (s *CredentialService) reclaimAgentCredential(id string) {
	if s.agentReclaim != nil {
		s.agentReclaim(id)
	}
}

// GetFor returns one credential view when viewer may see it.
func (s *CredentialService) GetFor(id, viewer string) (CredentialView, error) {
	var row models.Credential
	if err := s.db.Where("id = ?", strings.TrimSpace(id)).First(&row).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return CredentialView{}, ErrCredentialNotFound
		}
		return CredentialView{}, err
	}
	if !currentCredential(row) || !agentCredentialVisible(row, viewer) {
		return CredentialView{}, ErrCredentialNotFound
	}
	return credentialView(row), nil
}

// AgentCredentialUse is one entry of a credential's usage history.
type AgentCredentialUse struct {
	At     time.Time `json:"at"`
	Actor  string    `json:"actor,omitempty"`
	RunID  string    `json:"runId,omitempty"`
	NodeID string    `json:"nodeId,omitempty"`
	Tool   string    `json:"tool"`
}

// AgentCredentialUses lists the latest uses of an Agent credential viewer may
// see. Without audit access a viewer sees only uses from their own sessions.
func (s *CredentialService) AgentCredentialUses(id, viewer string, limit int, everyone bool) ([]AgentCredentialUse, error) {
	view, err := s.GetFor(id, viewer)
	if err != nil {
		return nil, err
	}
	if view.Purpose != models.CredentialPurposeAgent {
		return nil, ErrCredentialNotFound
	}
	q := s.db.Where("action = ? AND resource_type = ? AND resource_id = ?", models.AuditActionCredentialUse, "credential", view.ID)
	if !everyone {
		q = q.Where("actor = ? AND unattributable = ?", viewer, false)
	}
	var rows []models.AuditEvent
	if err := q.Order("occurred_at desc").Limit(limit).Find(&rows).Error; err != nil {
		return nil, err
	}
	out := make([]AgentCredentialUse, 0, len(rows))
	for _, r := range rows {
		tool, _ := r.Payload["tool"].(string)
		actor := r.Actor
		if r.Unattributable {
			actor = ""
		}
		out = append(out, AgentCredentialUse{At: r.OccurredAt, Actor: actor, RunID: r.RunID, NodeID: r.NodeID, Tool: tool})
	}
	return out, nil
}

func isAgentCredentialID(id string) bool { return agentCredentialIDPat.MatchString(id) }
