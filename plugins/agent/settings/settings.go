// Package settings owns agent deployment options and their environment overrides.
package settings

import (
	"strings"
	"time"

	source "github.com/cocofhu/grasp/kernel/config"
)

// CodexLoginConfig controls how the platform renews Codex ChatGPT logins. The
// platform is the only holder of the refresh token; sandboxes get copies
// without it.
type CodexLoginConfig struct {
	// RefreshLead renews a login this long before its access token expires.
	RefreshLead string `yaml:"refresh_lead"`
	// CheckInterval is how often logins are checked.
	CheckInterval string `yaml:"check_interval"`
	// AuthBaseURL is the OpenAI auth server (token renewal and device login).
	AuthBaseURL string `yaml:"auth_base_url"`
}

// CodexRefreshLead returns codex_login.refresh_lead (default 96h).
func (c CodexLoginConfig) CodexRefreshLead() time.Duration {
	if d := source.Duration(c.RefreshLead, 0); d > 0 {
		return d
	}
	return 96 * time.Hour
}

// CodexCheckInterval returns codex_login.check_interval (default 10m).
func (c CodexLoginConfig) CodexCheckInterval() time.Duration {
	if d := source.Duration(c.CheckInterval, 0); d > 0 {
		return d
	}
	return 10 * time.Minute
}

// CodexAuthBaseURL returns codex_login.auth_base_url (default https://auth.openai.com).
func (c CodexLoginConfig) CodexAuthBaseURL() string {
	if v := strings.TrimRight(strings.TrimSpace(c.AuthBaseURL), "/"); v != "" {
		return v
	}
	return "https://auth.openai.com"
}

func (c *CodexLoginConfig) ApplyEnv(env source.Env) {
	if v := env("GRASP_CODEX_LOGIN_REFRESH_LEAD"); v != "" {
		c.RefreshLead = v
	}
	if v := env("GRASP_CODEX_LOGIN_CHECK_INTERVAL"); v != "" {
		c.CheckInterval = v
	}
	if v := env("GRASP_CODEX_LOGIN_AUTH_BASE_URL"); v != "" {
		c.AuthBaseURL = v
	}
}

// GitHubConfig enables "Sign in with GitHub" (OAuth device flow) for
// github.com installation credentials. The OAuth App must have "Enable Device
// Flow" checked; the device flow needs no client secret.
type GitHubConfig struct {
	// OAuthClientID is the public client ID of the deployment's OAuth App.
	// Empty hides the sign-in option; tokens are then pasted manually.
	OAuthClientID string `yaml:"oauth_client_id"`
}

func (g *GitHubConfig) ApplyEnv(env source.Env) {
	if v := env("GRASP_GITHUB_OAUTH_CLIENT_ID"); v != "" {
		g.OAuthClientID = v
	}
}

// SecurityConfig supplies the installation credential key. Inject it from
// a secret manager, pin it at boot and rotate offline with rotate-secrets.
type SecurityConfig struct {
	// SecretsKey is a base64-encoded 32-byte AES-256 key. Empty disables
	// credential encryption (secrets cannot be saved).
	SecretsKey string `yaml:"secrets_key"`
}

func (s *SecurityConfig) ApplyEnv(env source.Env) {
	if v := env("GRASP_SECRETS_KEY"); v != "" {
		s.SecretsKey = v
	}
}

// Config holds catalog locations and device-login settings. The client ID
// is resolved for each login so a config reload applies to new flows.
type Config struct {
	ProfilesRoot        string
	SharedAgentRoot     string
	OpenCodeCatalogURL  string
	GitHubOAuthClientID func() string
	CodexAuthBaseURL    string
}
