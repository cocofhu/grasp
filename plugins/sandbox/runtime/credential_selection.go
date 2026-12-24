package runtime

import (
	"strings"

	"github.com/cocofhu/grasp/plugins/agent/catalog/api/clicatalog"
	"github.com/cocofhu/grasp/plugins/agent/credentials/api/envauth"
)

// CredentialEnvKeyForBackend is the installation credential environment key for a coding
// backend. Every platform credential is bound to its selected coding tool.
func CredentialEnvKeyForBackend(backend string) string {
	switch clicatalog.Backend(strings.TrimSpace(backend)) {
	case clicatalog.BackendCursor:
		return envauth.EnvCursorAPIKey
	case clicatalog.BackendClaudeCode:
		return envauth.EnvClaudeAPIKey
	case clicatalog.BackendCodeBuddy:
		return envauth.EnvCodeBuddyAPIKey
	case clicatalog.BackendTrae:
		return envauth.EnvTraeAPIKey
	case clicatalog.BackendCodex:
		return envauth.EnvCodexAuthFile
	case clicatalog.BackendOpenCode:
		return envauth.EnvOpenCodeAPIKey
	case clicatalog.BackendDeepSeekHarness:
		return envauth.EnvDeepSeekAPIKey
	case clicatalog.BackendKimiCode:
		return envauth.EnvKimiCodeAPIKey
	default:
		return ""
	}
}

// ApplyCredentialBindings applies explicit per-Agent choices after inherited defaults.
// A missing binding inherits; nil and unresolved IDs explicitly remove the value.
func ApplyCredentialBindings(env, creds map[string]string, bindings map[string]*string, resolve envauth.SelectedCredentialFunc) {
	for key, id := range bindings {
		key = strings.TrimSpace(key)
		if key == "" || envauth.IsPlatformReservedEnvKey(key) || envauth.IsSecretEnvKey(key) || envauth.IsGitAuthorizationEnvKey(key) {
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
