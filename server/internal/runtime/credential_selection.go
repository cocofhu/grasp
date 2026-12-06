package runtime

import (
	"strings"

	"github.com/cocofhu/grasp/internal/envauth"
	"github.com/cocofhu/grasp/internal/models"
)

// SelectedCredentialFunc returns one credential's env key and plaintext.
// ok is false when the id is unknown, cleared, or has no secret.
type SelectedCredentialFunc func(credentialID string) (envKey, value string, ok bool)

// GitCredentialValue resolves the selected secret and its allowed host from the
// same stored row. The host is an authority boundary, not an Agent override.
type GitCredentialValue struct {
	EnvKey string `json:"envKey"`
	Secret string `json:"-"`
	Host   string `json:"host,omitempty"`
	// KnownHosts belongs to the same SSH key row; empty means none configured.
	KnownHosts string `json:"-"`
	// Login is the GitHub account recorded at sign-in; empty when unknown.
	Login string `json:"login,omitempty"`
}

// GitCredentialFunc returns one selected Git/SSH credential with its metadata.
type GitCredentialFunc func(credentialID string) (GitCredentialValue, bool)

// CredentialEnvKeyForBackend is the workspace-credential env key for a coding
// backend. Every platform credential is bound to its selected coding tool.
func CredentialEnvKeyForBackend(backend string) string {
	switch models.AcpBackend(strings.TrimSpace(backend)) {
	case models.AcpBackendCursor:
		return envauth.EnvCursorAPIKey
	case models.AcpBackendClaudeCode:
		return envauth.EnvClaudeAPIKey
	case models.AcpBackendCodeBuddy:
		return envauth.EnvCodeBuddyAPIKey
	case models.AcpBackendTrae:
		return envauth.EnvTraeAPIKey
	case models.AcpBackendCodex:
		return envauth.EnvCodexAuthFile
	case models.AcpBackendOpenCode:
		return envauth.EnvOpenCodeAPIKey
	case models.AcpBackendDeepSeekHarness:
		return envauth.EnvDeepSeekAPIKey
	case models.AcpBackendKimiCode:
		return envauth.EnvKimiCodeAPIKey
	default:
		return ""
	}
}

// ApplyCredentialBindings applies explicit per-Agent choices after inherited defaults.
// A missing binding inherits; nil and unresolved IDs explicitly remove the value.
func ApplyCredentialBindings(env, creds map[string]string, bindings map[string]*string, resolve SelectedCredentialFunc) {
	for key, id := range bindings {
		key = strings.TrimSpace(key)
		if key == "" || envauth.IsPlatformReservedEnvKey(key) || envauth.IsSecretEnvKey(key) || IsGitAuthorizationEnvKey(key) {
			continue
		}
		delete(env, key)
		delete(creds, key)
		if id == nil || resolve == nil {
			continue
		}
		actual, value, ok := resolve(strings.TrimSpace(*id))
		if ok && actual == key && strings.TrimSpace(value) != "" {
			if env != nil {
				env[key] = value
			}
			if creds != nil {
				creds[key] = value
			}
		}
	}
}
