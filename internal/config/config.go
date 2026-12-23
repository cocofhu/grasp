// Package config holds the typed runtime configuration, loaded from a single
// YAML file (CONFIG_PATH, default "config.yaml") and supporting hot-reload.
//
// Config is a single YAML file. In Kubernetes it is typically mounted read-only
// at CONFIG_PATH from a ConfigMap; the process watches the file via fsnotify
// (see watcher.go). **Do not bake config into the image.**
//
// Precedence: explicit env > config file > code defaults.
// High-sensitivity secrets (e.g. gateway credentials) should be injected via K8s
// Secret env overrides, not ConfigMap / image. ACP and Git host credentials
// are not platform config; they live in installation credentials.
package config

import (
	"fmt"
	"net"
	"net/url"
	"os"
	"strconv"
	"strings"
	"sync/atomic"

	"github.com/rs/zerolog/log"
	"gopkg.in/yaml.v3"

	"github.com/cocofhu/grasp/internal/config/source"
	preview "github.com/cocofhu/grasp/plugins/preview-expose/settings"
)

// Config is the resolved server configuration.
type Config struct {
	Plugins  map[string]yaml.Node `yaml:"plugins" json:"-"`
	Server   ServerConfig         `yaml:"server"`
	Preview  PreviewConfig        `yaml:"preview"`
	Database DatabaseConfig       `yaml:"database"`
	Engine   EngineConfig         `yaml:"engine"`
	Sandbox  SandboxConfig        `yaml:"sandbox"`
	Browser  BrowserConfig        `yaml:"browser"`
	Auth     AuthConfig           `yaml:"auth"`
	Security SecurityConfig       `yaml:"security"`
	Storage  StorageConfig        `yaml:"storage"`
	GitHub   GitHubConfig         `yaml:"github"`
	// CodexLogin tunes renewal of Codex ChatGPT logins managed by this installation.
	CodexLogin CodexLoginConfig `yaml:"codex_login"`
	// SandboxBackup stores workspace archives and controls restore-point retention for all sandboxes.
	SandboxBackup SandboxBackupConfig `yaml:"sandbox_backup"`
	// SSHGateway lets local IDEs open sandboxes over Remote-SSH.
	SSHGateway SSHGatewayConfig `yaml:"ssh_gateway"`
}

// GitHubOAuthClientID returns the trimmed device-flow client ID ("" = off).
func (c *Config) GitHubOAuthClientID() string {
	if c == nil {
		return ""
	}
	return strings.TrimSpace(c.GitHub.OAuthClientID)
}

// SecretsKeyFile is where a non-production server keeps an auto-generated
// secrets key when none is configured: next to the SQLite database. Empty for
// production, network databases and in-memory databases, which must configure a key.
func (c *Config) SecretsKeyFile() string {
	if strings.EqualFold(strings.TrimSpace(c.Server.DeploymentMode), "production") {
		return ""
	}
	return c.Database.LocalSecretsKeyPath()
}

// SecretsKey returns the configured at-rest encryption key (base64, 32 bytes),
// trimmed. Empty when unset.
func (c *Config) SecretsKey() string {
	return strings.TrimSpace(c.Security.SecretsKey)
}

type ServerConfig struct {
	Cluster     bool   `yaml:"cluster"`
	LinkTLSAddr string `yaml:"link_tls_addr"`
	LinkTLSDir  string `yaml:"link_tls_dir"`
	Port        int    `yaml:"port"`
	// TrustedProxies are the IP addresses or CIDRs allowed to set forwarded
	// client IP headers. An explicit empty list disables header trust.
	TrustedProxies []string `yaml:"trusted_proxies"`
	// DeploymentMode controls deployment defaults, including secret key storage.
	DeploymentMode string `yaml:"deployment_mode"`
	// MCPAdvertise is the base URL the in-container Cursor agent uses to reach
	// the session-scoped grasp-tool MCP. Empty defaults to
	// http://host.docker.internal:<port>.
	MCPAdvertise string `yaml:"mcp_advertise"`
	// PublicAdvertise is the browser-facing base URL for preview proxy links.
	// Empty defaults to http://localhost:<port>.
	PublicAdvertise string `yaml:"public_advertise"`
	// FrameAncestors lists the origins (space or comma separated) that may
	// embed workspace pages in an iframe. Empty forbids embedding.
	FrameAncestors string `yaml:"frame_ancestors"`
}

func (s ServerConfig) TrustedProxyRanges() []string {
	if s.TrustedProxies == nil {
		return []string{"127.0.0.1", "::1"}
	}
	return s.TrustedProxies
}

const (
	httpScheme  = "http"
	httpsScheme = "https"
)

// FrameAncestorOrigins returns the valid http(s) origins in FrameAncestors
// and the entries that are not origins.
func (s ServerConfig) FrameAncestorOrigins() (origins, invalid []string) {
	seen := map[string]bool{}
	for _, raw := range strings.FieldsFunc(s.FrameAncestors, func(r rune) bool { return r == ',' || r == ' ' || r == '\t' || r == '\n' }) {
		u, err := url.Parse(raw)
		if err != nil || (u.Scheme != httpScheme && u.Scheme != httpsScheme) || u.Host == "" ||
			u.User != nil || strings.ContainsAny(u.Host, "*") || (u.Path != "" && u.Path != "/") || u.RawQuery != "" || u.Fragment != "" {
			invalid = append(invalid, raw)
			continue
		}
		origin := strings.ToLower(u.Scheme + "://" + u.Host)
		if !seen[origin] {
			seen[origin] = true
			origins = append(origins, origin)
		}
	}
	return origins, invalid
}

// appConfig holds the current configuration atomically for concurrent-safe
// reload (ConfigMap / fsnotify). The composition root reads it through GetConfig.
var appConfig atomic.Pointer[Config]

// GetConfig returns the current configuration snapshot. Safe for concurrent use.
func GetConfig() *Config { return appConfig.Load() }

// StoreConfig atomically replaces the live configuration. Used by Load(),
// Reload(), and tests.
func StoreConfig(c *Config) { appConfig.Store(c) }

// Load reads, resolves and stores the configuration from path.
func Load(path string) error {
	c, err := parse(path)
	if err != nil {
		return err
	}
	StoreConfig(c)
	return nil
}

// Reload re-reads the config file, re-applies env overrides and defaults, and
// atomically swaps the live config. Returns the new config so callers (e.g.
// the watcher) can diff against the old one.
func Reload(path string) (*Config, error) {
	c, err := parse(path)
	if err != nil {
		return nil, err
	}
	StoreConfig(c)
	return c, nil
}

// parse reads the YAML file, then applies env overrides and defaults so the
// final priority is env > file > default. A missing file is NOT an error: the
// server boots from env/defaults with zero external dependencies (e.g. local
// dev, or before the ConfigMap is mounted). A present-but-malformed
// file is a hard error.
func parse(path string) (*Config, error) {
	c := &Config{}
	data, err := os.ReadFile(path)
	switch {
	case err == nil:
		if err := source.Decode(data, c); err != nil {
			return nil, fmt.Errorf("parse config %q: %w", path, err)
		}
	case os.IsNotExist(err):
		log.Info().Str("path", path).Msg("config: file not found; using env/defaults")
	default:
		return nil, fmt.Errorf("read config %q: %w", path, err)
	}
	if err := applyEnvOverrides(c); err != nil {
		return nil, err
	}
	setDefaults(c)
	if err := validateDeployment(c); err != nil {
		return nil, err
	}
	_, warnings, err := preview.Resolve(c.PreviewOptions())
	if err != nil {
		return nil, err
	}
	for _, w := range warnings {
		log.Warn().Msg(w)
	}
	return c, nil
}

func validateDeployment(c *Config) error {
	if err := c.Engine.Validate(); err != nil {
		return err
	}
	if c.Server.Cluster && (c.Database.Driver == DatabaseDriverSQLite || c.SecretsKey() == "") {
		return fmt.Errorf("server.cluster requires a network database and an explicit secrets key")
	}
	if err := c.Database.Validate(); err != nil {
		return err
	}
	for _, address := range c.Server.TrustedProxyRanges() {
		if net.ParseIP(address) == nil {
			if _, _, err := net.ParseCIDR(address); err != nil {
				return fmt.Errorf("server.trusted_proxies must contain IP addresses or CIDRs")
			}
		}
	}
	if err := c.Sandbox.Validate(); err != nil {
		return err
	}
	if err := c.Storage.S3.Validate(); err != nil {
		return err
	}
	return c.SSHGateway.Validate()
}

// PreviewOptions projects the server and Runner sections into policy inputs.
// The preview-expose plugin owns validation and the runtime selector.
func (c *Config) PreviewOptions() preview.PolicyOptions {
	return preview.PolicyOptions{
		GlobalStrategy:  c.Preview.Expose.Strategy,
		GlobalBaseURL:   c.Preview.Expose.Subdomain.BaseURL,
		PublicAdvertise: c.Server.PublicAdvertise,
		Production:      strings.EqualFold(strings.TrimSpace(c.Server.DeploymentMode), "production"),
		Connections:     c.Sandbox.PreviewConnections(),
	}
}

// applyEnvOverrides lets explicit env vars win over the file. Secrets such as
// gateway credentials are injected here from K8s Secret-backed env.
func applyEnvOverrides(c *Config) error {
	env := source.Env(os.Getenv)
	if value := env("GRASP_CLUSTER"); value != "" {
		enabled, err := strconv.ParseBool(value)
		if err != nil {
			return fmt.Errorf("GRASP_CLUSTER must be a boolean")
		}
		c.Server.Cluster = enabled
	}
	if v := env("GRASP_LINK_TLS_ADDR"); v != "" {
		c.Server.LinkTLSAddr = v
	}
	if v := env("GRASP_LINK_TLS_DIR"); v != "" {
		c.Server.LinkTLSDir = v
	}
	if v := env.Int("GRASP_PORT"); v != 0 {
		c.Server.Port = v
	}
	if v := env("GRASP_TRUSTED_PROXIES"); v != "" {
		c.Server.TrustedProxies = strings.Fields(strings.ReplaceAll(v, ",", " "))
	}
	if v := env("GRASP_DEPLOYMENT_MODE"); v != "" {
		c.Server.DeploymentMode = v
	}
	if v := env("GRASP_MCP_ADVERTISE"); v != "" {
		c.Server.MCPAdvertise = v
	}
	if v := env("GRASP_PUBLIC_ADVERTISE"); v != "" {
		c.Server.PublicAdvertise = v
	}
	if v := env("GRASP_FRAME_ANCESTORS"); v != "" {
		c.Server.FrameAncestors = v
	}
	c.Preview.ApplyEnv(env)
	c.Database.ApplyEnv(env)
	c.Engine.ApplyEnv(env)
	c.Auth.ApplyEnv(env)
	c.Security.ApplyEnv(env)
	c.Storage.ApplyEnv(env)
	c.SandboxBackup.ApplyEnv(env)
	c.GitHub.ApplyEnv(env)
	c.CodexLogin.ApplyEnv(env)
	c.SSHGateway.ApplyEnv(env)
	return c.Sandbox.ApplyEnv(env)
}

// setDefaults fills any still-empty fields with the built-in defaults. Runs
// after env+file so a default (MCPAdvertise) can derive from the final port.
func setDefaults(c *Config) {
	if c.Server.Port == 0 {
		c.Server.Port = 8080
	}
	if c.Server.DeploymentMode == "" {
		c.Server.DeploymentMode = "development"
	}
	c.Database.SetDefaults()
	c.Engine.SetDefaults()
	c.Storage.SetDefaults()
	c.SandboxBackup.SetDefaults()
	c.SSHGateway.SetDefaults()
	c.Sandbox.SetDefaults()
	c.Browser.SetDefaults()
	if c.Server.MCPAdvertise == "" {
		c.Server.MCPAdvertise = fmt.Sprintf("http://host.docker.internal:%d", c.Server.Port)
	} else {
		c.Server.MCPAdvertise = RewriteMisconfiguredMCPAdvertise(c.Server.MCPAdvertise)
	}
	if c.Server.PublicAdvertise == "" {
		c.Server.PublicAdvertise = fmt.Sprintf("http://localhost:%d", c.Server.Port)
	}
	if _, invalid := c.Server.FrameAncestorOrigins(); len(invalid) > 0 {
		log.Warn().Strs("frame_ancestors", invalid).Msg("ignoring frame_ancestors entries that are not http(s) origins")
	}
}

// RewriteMisconfiguredMCPAdvertise normalizes mcp_advertise input. Historically
// this rewrote deployment-specific SPA hosts to an API ingress; that map is
// empty for the public tree, so the value is returned trimmed and unchanged.
// Callers should set mcp_advertise to a URL that actually serves /mcp/sessions/:id
// (for local compose, typically host.docker.internal or the server listen address).
func RewriteMisconfiguredMCPAdvertise(raw string) string {
	return strings.TrimSpace(raw)
}

// EffectiveMCPAdvertise returns the live mcp_advertise base URL (no trailing
// slash). Prefer this at sandbox-injection time so config reloads take effect
// without relying on a frozen Options snapshot.
func EffectiveMCPAdvertise() string {
	cfg := appConfig.Load()
	if cfg == nil {
		return ""
	}
	return strings.TrimRight(RewriteMisconfiguredMCPAdvertise(cfg.Server.MCPAdvertise), "/")
}

// ResolveMCPAdvertise returns the base URL for sandbox MCP injection:
// live EffectiveMCPAdvertise when set, otherwise the boot-time Options fallback.
func ResolveMCPAdvertise(fallback string) string {
	if base := EffectiveMCPAdvertise(); base != "" {
		return base
	}
	return strings.TrimRight(RewriteMisconfiguredMCPAdvertise(fallback), "/")
}
