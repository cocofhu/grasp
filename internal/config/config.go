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
	"bytes"
	"fmt"
	"io"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/rs/zerolog/log"
	"gopkg.in/yaml.v3"

	"github.com/cocofhu/grasp/internal/envauth"
	"github.com/cocofhu/grasp/internal/previewexpose"
)

// Config is the resolved server configuration.
type Config struct {
	Plugins map[string]yaml.Node `yaml:"plugins" json:"-"`
	// RedisURL enables optional tenant-scoped wakeups. Supplied only via the environment.
	RedisURL string         `yaml:"-" json:"-"`
	Server   ServerConfig   `yaml:"server"`
	Preview  PreviewConfig  `yaml:"preview"`
	Database DatabaseConfig `yaml:"database"`
	Engine   EngineConfig   `yaml:"engine"`
	Sandbox  SandboxConfig  `yaml:"sandbox"`
	Browser  BrowserConfig  `yaml:"browser"`
	Auth     AuthConfig     `yaml:"auth"`
	Security SecurityConfig `yaml:"security"`
	Storage  StorageConfig  `yaml:"storage"`
	GitHub   GitHubConfig   `yaml:"github"`
	// CodexLogin tunes renewal of Codex ChatGPT logins managed by this installation.
	CodexLogin CodexLoginConfig `yaml:"codex_login"`
	// SandboxBackup stores workspace archives and controls restore-point retention for all sandboxes.
	SandboxBackup SandboxBackupConfig `yaml:"sandbox_backup"`
	// SSHGateway lets local IDEs open sandboxes over Remote-SSH.
	SSHGateway SSHGatewayConfig `yaml:"ssh_gateway"`

	previewExpose *previewexpose.Policy
}

// SSHGatewayConfig is the built-in SSH gateway. The SSH user name selects the
// sandbox ("sbx-<id>"); users authenticate with keys registered in Settings.
type SSHGatewayConfig struct {
	Enabled bool `yaml:"enabled"`
	// Listen is the TCP address the gateway binds, e.g. ":2222".
	Listen string `yaml:"listen"`
	// PublicHost and PublicPort are what users put in ~/.ssh/config. An empty
	// host means the host name the browser used; 0 port means the Listen port.
	PublicHost string `yaml:"public_host"`
	PublicPort int    `yaml:"public_port"`
	// HostKeyPath must be persistent and shared by replicas; it is created on first start.
	HostKeyPath        string `yaml:"host_key_path"`
	MaxConns           int    `yaml:"max_conns"`
	MaxConnsPerSandbox int    `yaml:"max_conns_per_sandbox"`
	// AdminsOnly limits the gateway to admin accounts.
	AdminsOnly bool `yaml:"admins_only"`
}

// ListenPort is the port part of Listen, or 0 when it has none.
func (g SSHGatewayConfig) ListenPort() int {
	_, port, err := net.SplitHostPort(g.Listen)
	if err != nil {
		return 0
	}
	n, _ := strconv.Atoi(port)
	return n
}

// PreviewExposePolicy is the per-connection preview exposure policy resolved
// and validated when the config was parsed.
func (c *Config) PreviewExposePolicy() *previewexpose.Policy { return c.previewExpose }

// SandboxBackupConfig controls workspace restore points and retention.
type SandboxBackupConfig struct {
	LocalDir string `yaml:"local_dir"`
	// MaxBytes caps one compressed archive; a larger workspace cannot stop.
	MaxBytes int64 `yaml:"max_bytes"`
	// Keep is the number of successful restore points retained per sandbox, for both files and E2B snapshots. 0 = 1.
	Keep int `yaml:"keep"`
}

// S3Config is an S3-compatible bucket (AWS, MinIO, COS, OSS...).
type S3Config struct {
	// Endpoint is an HTTP(S) origin. Empty uses the AWS endpoint for Region.
	Endpoint        string `yaml:"endpoint"`
	Region          string `yaml:"region"`
	Bucket          string `yaml:"bucket"`
	Prefix          string `yaml:"prefix"`
	AccessKeyID     string `yaml:"access_key_id"`
	SecretAccessKey string `yaml:"secret_access_key"`
	// PathStyle addresses the bucket in the path; most self-hosted servers need it.
	PathStyle bool `yaml:"path_style"`
}

// Enabled selects the shared S3 bucket for attachments and archives.
func (s S3Config) Enabled() bool { return strings.TrimSpace(s.Bucket) != "" }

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
func (c *Config) CodexRefreshLead() time.Duration {
	if d := parseDuration(c.CodexLogin.RefreshLead, 0); d > 0 {
		return d
	}
	return 96 * time.Hour
}

// CodexCheckInterval returns codex_login.check_interval (default 10m).
func (c *Config) CodexCheckInterval() time.Duration {
	if d := parseDuration(c.CodexLogin.CheckInterval, 0); d > 0 {
		return d
	}
	return 10 * time.Minute
}

// CodexAuthBaseURL returns codex_login.auth_base_url (default https://auth.openai.com).
func (c *Config) CodexAuthBaseURL() string {
	if v := strings.TrimRight(strings.TrimSpace(c.CodexLogin.AuthBaseURL), "/"); v != "" {
		return v
	}
	return "https://auth.openai.com"
}

// GitHubConfig enables "Sign in with GitHub" (OAuth device flow) for
// github.com installation credentials. The OAuth App must have "Enable Device
// Flow" checked; the device flow needs no client secret.
type GitHubConfig struct {
	// OAuthClientID is the public client ID of the deployment's OAuth App.
	// Empty hides the sign-in option; tokens are then pasted manually.
	OAuthClientID string `yaml:"oauth_client_id"`
}

// GitHubOAuthClientID returns the trimmed device-flow client ID ("" = off).
func (c *Config) GitHubOAuthClientID() string {
	if c == nil {
		return ""
	}
	return strings.TrimSpace(c.GitHub.OAuthClientID)
}

// StorageConfig selects how attachment bytes are persisted (DB keeps refs only).
type StorageConfig struct {
	// S3 is shared by attachments and compressed sandbox restore points.
	S3 S3Config `yaml:"s3"`
	// BlobsRoot is the mounted directory for payloads and local objects.
	BlobsRoot string `yaml:"blobs_root"`
	// MaxFileBytes limits one Agent file import (default 128 MiB).
	MaxFileBytes int64 `yaml:"max_file_bytes"`
}

// SecurityConfig supplies the installation credential key. Inject it from
// a secret manager, pin it at boot and rotate offline with rotate-secrets.
type SecurityConfig struct {
	// SecretsKey is a base64-encoded 32-byte AES-256 key. Empty disables
	// credential encryption (secrets cannot be saved).
	SecretsKey string `yaml:"secrets_key"`
}

// SecretsKeyFile is where a non-production server keeps an auto-generated
// secrets key when none is configured: next to the SQLite database. Empty for
// production, network databases and in-memory databases, which must configure a key.
func (c *Config) SecretsKeyFile() string {
	if strings.EqualFold(strings.TrimSpace(c.Server.DeploymentMode), "production") {
		return ""
	}
	if c.Database.Driver != DatabaseDriverSQLite {
		return ""
	}
	p := strings.TrimSpace(c.Database.Path)
	if p == "" || p == ":memory:" || strings.HasPrefix(p, "file:") {
		return ""
	}
	return filepath.Join(filepath.Dir(p), "secrets.key")
}

// SecretsKey returns the configured at-rest encryption key (base64, 32 bytes),
// trimmed. Empty when unset.
func (c *Config) SecretsKey() string {
	return strings.TrimSpace(c.Security.SecretsKey)
}

// BrowserConfig configures the server-side VNC preview path. Each preview
// sandbox embeds Xvfb+Chromium+x11vnc+websockify; the platform dials that
// sandbox over CDP/websockify (no global browser pool). See plugins/agent-loop/browser.
// VNC preview is always available.
type BrowserConfig struct {
	// MaxTabs caps globally concurrent preview tabs (one per viewer session).
	MaxTabs int `yaml:"max_tabs"`
	// MaxTabsPerContainer caps tabs per sandbox desktop; VNC shows one X display
	// per sandbox, so the default is 1.
	MaxTabsPerContainer int `yaml:"max_tabs_per_container"`
	// TabIdleTTLSeconds frees a tab with no activity for this long. 0 = 300.
	TabIdleTTLSeconds int `yaml:"tab_idle_ttl_seconds"`
	// ContainerIdleTTLSeconds drops a cached CDP attachment after the sandbox
	// has held zero tabs for this long (does not destroy the sandbox). 0 = 600.
	ContainerIdleTTLSeconds int `yaml:"container_idle_ttl_seconds"`
	// DesktopIdleTTLSeconds releases a sandbox's preview page after no viewer has
	// been attached for this long. A page the platform opened is closed; the
	// Agent's own page is only detached. 0 keeps the page (and its screen state)
	// until the sandbox goes away.
	DesktopIdleTTLSeconds int `yaml:"desktop_idle_ttl_seconds"`
}

// TabIdleTTL returns the per-tab idle lifetime before it is freed.
func (c *Config) TabIdleTTL() time.Duration {
	return time.Duration(c.Browser.TabIdleTTLSeconds) * time.Second
}

// ContainerIdleTTL returns how long an empty Chromium container is kept.
func (c *Config) ContainerIdleTTL() time.Duration {
	return time.Duration(c.Browser.ContainerIdleTTLSeconds) * time.Second
}

// DesktopIdleTTL returns how long an unwatched sandbox preview page is kept
// (0 = for the sandbox's lifetime).
func (c *Config) DesktopIdleTTL() time.Duration {
	return time.Duration(c.Browser.DesktopIdleTTLSeconds) * time.Second
}

// AuthConfig controls the lifetime of database-backed login sessions.
type AuthConfig struct {
	SessionTTL string `yaml:"session_ttl"`
}

// SessionTTLDuration returns the fixed session lifetime (default 7 days).
func (a AuthConfig) SessionTTLDuration() time.Duration {
	if d := parseDuration(a.SessionTTL, 0); d > 0 {
		return d
	}
	return 7 * 24 * time.Hour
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

// PreviewConfig configures global defaults for browser-facing app previews.
type PreviewConfig struct {
	Expose PreviewExposeConfig `yaml:"expose"`
}

// PreviewExposeConfig selects how previews are exposed to browsers.
type PreviewExposeConfig struct {
	// Strategy is auto (default), subdomain, or none.
	Strategy  string                 `yaml:"strategy"`
	Subdomain PreviewSubdomainConfig `yaml:"subdomain"`
}

// PreviewSubdomainConfig configures wildcard subdomain preview origins.
type PreviewSubdomainConfig struct {
	// BaseURL is an HTTP(S) DNS origin whose wildcard subdomains route to Grasp.
	BaseURL string `yaml:"base_url"`
}

// FrameAncestorOrigins returns the valid http(s) origins in FrameAncestors
// and the entries that are not origins.
func (s ServerConfig) FrameAncestorOrigins() (origins, invalid []string) {
	seen := map[string]bool{}
	for _, raw := range strings.FieldsFunc(s.FrameAncestors, func(r rune) bool { return r == ',' || r == ' ' || r == '\t' || r == '\n' }) {
		u, err := url.Parse(raw)
		if err != nil || !previewexpose.HTTPScheme(u.Scheme).Valid() || u.Host == "" ||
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

const DefaultMaxOpenConns = 20

type DatabaseConfig struct {
	MaxOpenConns int `yaml:"max_open_conns"`
	// TenantID pins this process to a pre-provisioned installation.
	TenantID string `yaml:"tenant_id"`
	// Driver defaults to SQLite. Network databases require an explicit driver.
	Driver DatabaseDriver `yaml:"driver"`
	// Path is the SQLite file; ":memory:" is honored for tests.
	Path string `yaml:"path"`
	// DSN is the connection string for a network database.
	DSN string `yaml:"dsn"`
}

type EngineConfig struct {
	MaxConcurrentTurns int `yaml:"max_concurrent_turns"`
	// ProfilesRoot is where skill profiles (rules) are stored.
	ProfilesRoot string `yaml:"profiles_root"`
}

// SandboxConfig has no image setting: the gateway owns its default image and
// environment profiles (GET /api/v1/capabilities).
type SandboxConfig struct {
	// Runners are stable, named connections. DefaultRunner affects creates
	// only; existing opaque sandbox IDs retain their original connection.
	Runners       []RunnerConfig `yaml:"runners"`
	DefaultRunner string         `yaml:"default_runner"`
	// OpenCodeCatalogURL overrides where the OpenCode model catalog is read from
	// (models.dev by default). Point it at a mirror when egress is restricted.
	OpenCodeCatalogURL string `yaml:"opencode_catalog_url"`
	// Env is the vendor-neutral set of environment variables injected into
	// every sandbox container.
	Env map[string]string `yaml:"env"`
	// AcpEnv is the vendor-neutral map of ACP backend options merged into
	// every sandbox container's environment (after Env).
	AcpEnv map[string]string `yaml:"acp_env"`
	// ChatIdleTimeoutSeconds. Ignored with a startup warning when set.
	AgentChatTimeoutSeconds int `yaml:"agent_chat_timeout_seconds"`
	// ChatIdleTimeoutSeconds is the Agent no-activity limit: the sandbox bridge
	// ends a turn that has shown no output, CPU or IO for this long (after one
	// resume). 0 = default 1200. The settings page can override it at runtime.
	ChatIdleTimeoutSeconds int `yaml:"chat_idle_timeout_seconds"`
	// CreateTimeoutSeconds bounds how long grasp waits for the gateway to
	// report a running sandbox (cold-start: image pull + PVC attach + git clone
	// + boot). Must stay >= the gateway's FinalizeTimeout, else grasp gives
	// up before provisioning finishes. 0 = default 1200 (20 min).
	CreateTimeoutSeconds int `yaml:"sandbox_create_timeout_seconds"`
	// IdleTTLMinutes is how long after the last model turn ended an E2B sandbox
	// is saved and released; Docker/Kubernetes sandboxes are never released for
	// idleness. Running turns and queued requests protect it. 0 = 360.
	IdleTTLMinutes int `yaml:"idle_ttl_minutes"`
	// MemoryTrimIdleMinutes is how long after the last model turn ended an E2B
	// guest's page cache is first dropped and its free memory compacted, so the
	// host pool gets it back. 0 = 10; negative disables trims.
	MemoryTrimIdleMinutes int `yaml:"memory_trim_idle_minutes"`
	// MemoryTrimIntervalMinutes spaces later trims while the guest stays idle. 0 = 30.
	MemoryTrimIntervalMinutes int `yaml:"memory_trim_interval_minutes"`
	// MemoryTrimMinCacheMB skips a trim while the guest caches less than this. 0 = 1024.
	MemoryTrimMinCacheMB int `yaml:"memory_trim_min_cache_mb"`
	// MaxSandboxes is the shared admission limit across all sandbox purposes and drivers.
	// Creating, running and not-yet-reclaimed workloads count. 0 = 15.
	MaxSandboxes int `yaml:"max_sandboxes"`
	// MemoryMB is the memory limit (MiB) requested for every sandbox the
	// platform creates. It covers dockerd, browsers and the agent's own builds,
	// so a value too low gets the whole sandbox OOM-killed. 0 = follow the selected gateway/template.
	MemoryMB int `yaml:"sandbox_memory_mb"`
	// WorkDir is the host base directory under which per-sandbox ConfigHome
	// trees (rules/skills/mcp.json) are staged before gateway bundleUrl / SSH
	// inject into the sandbox. Empty = OS temp dir.
	WorkDir string `yaml:"work_dir"`
	// RuntimeBundle is the sandbox runtime bundle (.tgz from
	// scripts/build-sandbox-runtime.sh) served to every sandbox. Empty =
	// DefaultSandboxRuntimeBundle, where the server image ships it.
	RuntimeBundle string `yaml:"runtime_bundle"`
}

// DefaultSandboxRuntimeBundle is where server/Dockerfile places the bundle.
const DefaultSandboxRuntimeBundle = "/app/sandbox-runtime/sandbox-runtime.tgz"

// SandboxRuntimeBundle is the configured runtime bundle path, or the default.
func (c *Config) SandboxRuntimeBundle() string {
	if v := strings.TrimSpace(c.Sandbox.RuntimeBundle); v != "" {
		return v
	}
	return DefaultSandboxRuntimeBundle
}

// SandboxMemoryTrim returns the idle E2B guest trim schedule; idleAfter <= 0
// means disabled.
func (c *Config) SandboxMemoryTrim() (idleAfter, interval time.Duration, minCacheMiB int) {
	return time.Duration(c.Sandbox.MemoryTrimIdleMinutes) * time.Minute,
		time.Duration(c.Sandbox.MemoryTrimIntervalMinutes) * time.Minute, c.Sandbox.MemoryTrimMinCacheMB
}

// ChatIdleTimeout returns the per-turn idle (no-activity) window as a duration.
func (c *Config) ChatIdleTimeout() time.Duration {
	return time.Duration(c.Sandbox.ChatIdleTimeoutSeconds) * time.Second
}

// SandboxCreateTimeout returns how long Create waits for the gateway to report
// a running sandbox.
func (c *Config) SandboxCreateTimeout() time.Duration {
	return time.Duration(c.Sandbox.CreateTimeoutSeconds) * time.Second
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

func decodeConfig(data []byte, target any) error {
	d := yaml.NewDecoder(bytes.NewReader(data))
	d.KnownFields(true)
	if err := d.Decode(target); err != nil {
		if err == io.EOF {
			return nil
		}
		return err
	}
	if err := d.Decode(new(any)); err != io.EOF {
		return fmt.Errorf("expected one YAML document")
	}
	return nil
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
		if err := decodeConfig(data, c); err != nil {
			return nil, fmt.Errorf("parse config %q: %w", path, err)
		}
	case os.IsNotExist(err):
		log.Info().Str("path", path).Msg("config: file not found; using env/defaults")
	default:
		return nil, fmt.Errorf("read config %q: %w", path, err)
	}
	if err := readDeploymentEnv(c); err != nil {
		return nil, err
	}
	applyEnvOverrides(c)
	setDefaults(c)
	if err := validateDeployment(c); err != nil {
		return nil, err
	}
	policy, warnings, err := c.buildPreviewExposePolicy()
	if err != nil {
		return nil, err
	}
	for _, w := range warnings {
		log.Warn().Msg(w)
	}
	c.previewExpose = policy
	return c, nil
}

func readDeploymentEnv(c *Config) error {
	for _, key := range []string{"GRASP_SANDBOX_GATEWAYS", "GRASP_SANDBOX_DEFAULT_GATEWAY", "GRASP_SANDBOX_PRIVATE_ENDPOINTS"} {
		if env(key) != "" {
			return fmt.Errorf("%s has been removed, configure GRASP_SANDBOX_RUNNERS", key)
		}
	}
	if value := env("GRASP_SANDBOX_MEMORY_MB"); value != "" {
		if _, err := strconv.Atoi(value); err != nil {
			return fmt.Errorf("GRASP_SANDBOX_MEMORY_MB must be an integer")
		}
	}

	if value := env("GRASP_SANDBOX_RUNNERS"); value != "" {
		var runners []RunnerConfig
		if err := decodeConfig([]byte(value), &runners); err != nil || len(runners) == 0 {
			return fmt.Errorf("GRASP_SANDBOX_RUNNERS requires a nonempty list of runner pools")
		}
		c.Sandbox.Runners = runners
	}
	if value := env("GRASP_CLUSTER"); value != "" {
		enabled, err := strconv.ParseBool(value)
		if err != nil {
			return fmt.Errorf("GRASP_CLUSTER must be a boolean")
		}
		c.Server.Cluster = enabled
	}
	return nil
}

func validateDeployment(c *Config) error {
	if c.Engine.MaxConcurrentTurns < 0 {
		return fmt.Errorf("engine.max_concurrent_turns must be nonnegative")
	}
	if c.Server.Cluster && (c.Database.Driver == DatabaseDriverSQLite || c.SecretsKey() == "") {
		return fmt.Errorf("server.cluster requires a network database and an explicit secrets key")
	}
	if err := validateDatabase(c.Database); err != nil {
		return err
	}
	for _, address := range c.Server.TrustedProxyRanges() {
		if net.ParseIP(address) == nil {
			if _, _, err := net.ParseCIDR(address); err != nil {
				return fmt.Errorf("server.trusted_proxies must contain IP addresses or CIDRs")
			}
		}
	}
	if c.Sandbox.MemoryMB < 0 || (c.Sandbox.MemoryMB > 0 && c.Sandbox.MemoryMB < 1024) {
		return fmt.Errorf("sandbox.sandbox_memory_mb must be 0 (follow gateway) or at least 1024 MiB")
	}
	if err := c.Sandbox.ValidateRunners(); err != nil {
		return err
	}
	if err := rejectSandboxSecretEnv(c); err != nil {
		return err
	}
	if err := validateBucket(c.Storage.S3); err != nil {
		return err
	}
	if err := validateSSHGateway(c.SSHGateway); err != nil {
		return err
	}
	return nil
}

// buildPreviewExposePolicy validates and resolves per-connection preview exposure strategies.
func (c *Config) buildPreviewExposePolicy() (*previewexpose.Policy, []string, error) {
	conns := make([]previewexpose.ConnSpec, 0, len(c.Sandbox.Runners))
	for _, g := range c.Sandbox.Runners {
		st, base := "", ""
		if g.PreviewExpose != nil {
			st = g.PreviewExpose.Strategy
			base = g.PreviewExpose.Subdomain.BaseURL
		}
		conns = append(conns, previewexpose.ConnSpec{
			ConnID:   g.ID,
			Strategy: st,
			BaseURL:  base,
		})
	}
	return previewexpose.NewPolicy(previewexpose.PolicyOptions{
		GlobalStrategy:  c.Preview.Expose.Strategy,
		GlobalBaseURL:   c.Preview.Expose.Subdomain.BaseURL,
		PublicAdvertise: c.Server.PublicAdvertise,
		Production:      strings.EqualFold(strings.TrimSpace(c.Server.DeploymentMode), "production"),
		Connections:     conns,
	})
}

func validateDatabase(db DatabaseConfig) error {
	if db.MaxOpenConns < 0 {
		return fmt.Errorf("database.max_open_conns must be positive")
	}
	switch db.Driver {
	case DatabaseDriverSQLite:
		if db.DSN != "" {
			return fmt.Errorf("database.dsn requires database.driver mysql or postgres")
		}
	case DatabaseDriverMySQL, DatabaseDriverPostgres:
		if strings.TrimSpace(db.DSN) == "" {
			return fmt.Errorf("database.driver %s requires database.dsn", db.Driver)
		}
	default:
		return fmt.Errorf("database.driver must be sqlite, mysql, or postgres")
	}
	return nil
}

func validateSSHGateway(g SSHGatewayConfig) error {
	if !g.Enabled {
		return nil
	}
	if port := g.ListenPort(); port < 1 || port > 65535 {
		return fmt.Errorf("ssh_gateway.listen must be host:port, got %q", g.Listen)
	}
	if g.PublicPort < 0 || g.PublicPort > 65535 {
		return fmt.Errorf("ssh_gateway.public_port must be a TCP port")
	}
	if strings.ContainsAny(g.PublicHost, " /:@\r\n") {
		return fmt.Errorf("ssh_gateway.public_host must be a host name")
	}
	return nil
}

// rejectSandboxSecretEnv keeps credentials out of platform-wide sandbox env:
// they are injected from installation credentials only.
func rejectSandboxSecretEnv(c *Config) error {
	for field, env := range map[string]map[string]string{"sandbox.env": c.Sandbox.Env, "sandbox.acp_env": c.Sandbox.AcpEnv} {
		for k := range env {
			if envauth.IsSecretEnvKey(k) {
				return fmt.Errorf("%s: %s must be configured as a installation credential", field, k)
			}
		}
	}
	return nil
}

// applyEnvOverrides lets explicit env vars win over the file. Secrets such as
// gateway credentials are injected here from K8s Secret-backed env.
func applyEnvOverrides(c *Config) {
	if v := env("GRASP_TENANT_ID"); v != "" {
		c.Database.TenantID = v
	}
	c.RedisURL = env("GRASP_REDIS_URL")
	if v := env("GRASP_LINK_TLS_ADDR"); v != "" {
		c.Server.LinkTLSAddr = v
	}
	if v := env("GRASP_LINK_TLS_DIR"); v != "" {
		c.Server.LinkTLSDir = v
	}
	if v := envInt("GRASP_PORT"); v != 0 {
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
	if v := env("GRASP_PREVIEW_EXPOSE_STRATEGY"); v != "" {
		c.Preview.Expose.Strategy = v
	}
	if v := env("GRASP_PREVIEW_EXPOSE_SUBDOMAIN_BASE_URL"); v != "" {
		c.Preview.Expose.Subdomain.BaseURL = v
	}
	if v := env("GRASP_DB"); v != "" {
		c.Database.Path = v
	}
	if v := env("GRASP_DB_DRIVER"); v != "" {
		c.Database.Driver = DatabaseDriver(v)
	}
	if v := env("GRASP_DB_DSN"); v != "" {
		c.Database.DSN = v
	}
	if v := env("GRASP_DB_MAX_OPEN_CONNS"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n <= 0 {
			n = -1
		}
		c.Database.MaxOpenConns = n
	}
	applyEngineEnv(&c.Engine)
	applySandboxEnv(c)
	if v := env("GRASP_AUTH_SESSION_TTL"); v != "" {
		c.Auth.SessionTTL = v
	}
	if v := env("GRASP_SECRETS_KEY"); v != "" {
		c.Security.SecretsKey = v
	}
	if v := env("GRASP_BLOBS_ROOT"); v != "" {
		c.Storage.BlobsRoot = v
	}
	applyStorageEnv(c)
	if v := env("GRASP_MAX_FILE_BYTES"); v != "" {
		c.Storage.MaxFileBytes, _ = strconv.ParseInt(v, 10, 64)
	}
	if v := env("GRASP_GITHUB_OAUTH_CLIENT_ID"); v != "" {
		c.GitHub.OAuthClientID = v
	}
	if v := env("GRASP_CODEX_LOGIN_REFRESH_LEAD"); v != "" {
		c.CodexLogin.RefreshLead = v
	}
	if v := env("GRASP_CODEX_LOGIN_CHECK_INTERVAL"); v != "" {
		c.CodexLogin.CheckInterval = v
	}
	if v := env("GRASP_CODEX_LOGIN_AUTH_BASE_URL"); v != "" {
		c.CodexLogin.AuthBaseURL = v
	}
	applySSHGatewayEnv(c)
}

func applySandboxEnv(c *Config) {
	sandbox := &c.Sandbox
	if v := env("GRASP_SANDBOX_DEFAULT_RUNNER"); v != "" {
		sandbox.DefaultRunner = v
	}
	if v := env("GRASP_OPENCODE_CATALOG_URL"); v != "" {
		sandbox.OpenCodeCatalogURL = v
	}
	if v := env("GRASP_SANDBOX_ENV"); v != "" {
		mergeEnvList(c, v)
	}
	if v := envInt("GRASP_CHAT_IDLE_SEC"); v != 0 {
		sandbox.ChatIdleTimeoutSeconds = v
	}
	if v := envInt("GRASP_SANDBOX_CREATE_TIMEOUT_SEC"); v != 0 {
		sandbox.CreateTimeoutSeconds = v
	}
	if v := envInt("GRASP_SANDBOX_MEMORY_TRIM_IDLE_MIN"); v != 0 {
		sandbox.MemoryTrimIdleMinutes = v
	}
	if v := envInt("GRASP_SANDBOX_MEMORY_TRIM_INTERVAL_MIN"); v != 0 {
		sandbox.MemoryTrimIntervalMinutes = v
	}
	if v := envInt("GRASP_SANDBOX_MEMORY_TRIM_MIN_CACHE_MB"); v != 0 {
		sandbox.MemoryTrimMinCacheMB = v
	}
	if v := env("GRASP_SANDBOX_MEMORY_MB"); v != "" {
		sandbox.MemoryMB, _ = strconv.Atoi(v) // validated by parse before applying overrides
	}
	if v := env("GRASP_SANDBOX_WORK_DIR"); v != "" {
		sandbox.WorkDir = v
	}
	if v := env("GRASP_SANDBOX_RUNTIME_BUNDLE"); v != "" {
		sandbox.RuntimeBundle = v
	}
}

func applySSHGatewayEnv(c *Config) {
	g := &c.SSHGateway
	if v := env("GRASP_SSH_GATEWAY_ENABLED"); v != "" {
		g.Enabled, _ = strconv.ParseBool(v)
	}
	if v := env("GRASP_SSH_GATEWAY_LISTEN"); v != "" {
		g.Listen = v
	}
	if v := env("GRASP_SSH_GATEWAY_PUBLIC_HOST"); v != "" {
		g.PublicHost = v
	}
	if v := envInt("GRASP_SSH_GATEWAY_PUBLIC_PORT"); v != 0 {
		g.PublicPort = v
	}
	if v := env("GRASP_SSH_GATEWAY_HOST_KEY_PATH"); v != "" {
		g.HostKeyPath = v
	}
	if v := envInt("GRASP_SSH_GATEWAY_MAX_CONNS"); v != 0 {
		g.MaxConns = v
	}
	if v := envInt("GRASP_SSH_GATEWAY_MAX_CONNS_PER_SANDBOX"); v != 0 {
		g.MaxConnsPerSandbox = v
	}
	if v := env("GRASP_SSH_GATEWAY_ADMINS_ONLY"); v != "" {
		g.AdminsOnly, _ = strconv.ParseBool(v)
	}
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
	if c.Database.MaxOpenConns == 0 {
		c.Database.MaxOpenConns = DefaultMaxOpenConns
	}
	c.Database.Driver = DatabaseDriver(strings.ToLower(strings.TrimSpace(string(c.Database.Driver))))
	if c.Database.Driver == DatabaseDriverUnset {
		c.Database.Driver = DatabaseDriverSQLite
	}
	if c.Database.Driver == DatabaseDriverSQLite && c.Database.Path == "" {
		c.Database.Path = "grasp.db"
	}
	if c.Engine.ProfilesRoot == "" {
		c.Engine.ProfilesRoot = "data/profiles"
	}
	if c.Storage.BlobsRoot == "" {
		c.Storage.BlobsRoot = "data/blobs"
	}
	if c.SandboxBackup.LocalDir == "" {
		c.SandboxBackup.LocalDir = "data/sandbox-backups"
	}
	if c.SandboxBackup.MaxBytes <= 0 {
		c.SandboxBackup.MaxBytes = 4 << 30
	}
	if c.SandboxBackup.Keep <= 0 {
		c.SandboxBackup.Keep = 1
	}
	if c.SSHGateway.Listen == "" {
		c.SSHGateway.Listen = ":2222"
	}
	if c.SSHGateway.PublicPort == 0 {
		c.SSHGateway.PublicPort = c.SSHGateway.ListenPort()
	}
	if c.SSHGateway.HostKeyPath == "" {
		c.SSHGateway.HostKeyPath = "data/ssh-gateway/host_ed25519_key"
	}
	if c.SSHGateway.MaxConns <= 0 {
		c.SSHGateway.MaxConns = 200
	}
	if c.SSHGateway.MaxConnsPerSandbox <= 0 {
		c.SSHGateway.MaxConnsPerSandbox = 10
	}
	if c.Storage.MaxFileBytes <= 0 {
		c.Storage.MaxFileBytes = 128 << 20
	}
	setSandboxDefaults(c)
	if c.Browser.MaxTabs == 0 {
		c.Browser.MaxTabs = 16
	}
	if c.Browser.MaxTabsPerContainer == 0 {
		// One X desktop per sandbox; multiple viewers on the same sandbox share it.
		c.Browser.MaxTabsPerContainer = 1
	}
	if c.Browser.TabIdleTTLSeconds == 0 {
		c.Browser.TabIdleTTLSeconds = 300
	}
	if c.Browser.ContainerIdleTTLSeconds == 0 {
		c.Browser.ContainerIdleTTLSeconds = 600
	}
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

func setSandboxDefaults(c *Config) {
	sandbox := &c.Sandbox
	if sandbox.Runners == nil {
		sandbox.Runners = []RunnerConfig{{ID: "local", APIKeyEnv: "GRASP_RUNNER_SECRET"}}
	}
	if len(sandbox.Runners) == 1 && sandbox.DefaultRunner == "" {
		sandbox.DefaultRunner = sandbox.Runners[0].ID
	}
	mergeAcpEnv(c)
	if sandbox.ChatIdleTimeoutSeconds == 0 {
		sandbox.ChatIdleTimeoutSeconds = 1200
	}
	if sandbox.CreateTimeoutSeconds == 0 {
		sandbox.CreateTimeoutSeconds = 1200
	}
	if sandbox.IdleTTLMinutes <= 0 {
		sandbox.IdleTTLMinutes = 360
	}
	if sandbox.MemoryTrimIdleMinutes == 0 {
		sandbox.MemoryTrimIdleMinutes = 10
	}
	if sandbox.MemoryTrimIntervalMinutes <= 0 {
		sandbox.MemoryTrimIntervalMinutes = 30
	}
	if sandbox.MemoryTrimMinCacheMB <= 0 {
		sandbox.MemoryTrimMinCacheMB = 1024
	}
	if sandbox.MaxSandboxes <= 0 {
		sandbox.MaxSandboxes = 15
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

func parseDuration(s string, fallback time.Duration) time.Duration {
	s = strings.TrimSpace(s)
	if s == "" {
		return fallback
	}
	if strings.HasSuffix(s, "d") {
		n, err := strconv.Atoi(strings.TrimSuffix(s, "d"))
		if err == nil && n > 0 {
			return time.Duration(n) * 24 * time.Hour
		}
	}
	d, err := time.ParseDuration(s)
	if err != nil {
		return fallback
	}
	return d
}

// mergeEnvList parses a "K=V,K2=V2" list and merges it into Sandbox.Env (the
// generic, vendor-neutral env injected into every sandbox).
func mergeAcpEnv(c *Config) {
	if c.Sandbox.AcpEnv == nil {
		return
	}
	if c.Sandbox.Env == nil {
		c.Sandbox.Env = map[string]string{}
	}
	for k, v := range c.Sandbox.AcpEnv {
		if strings.TrimSpace(k) == "" {
			continue
		}
		c.Sandbox.Env[k] = v
	}
}

func mergeEnvList(c *Config, list string) {
	for _, pair := range strings.Split(list, ",") {
		pair = strings.TrimSpace(pair)
		if pair == "" {
			continue
		}
		k, v, ok := strings.Cut(pair, "=")
		k = strings.TrimSpace(k)
		if !ok || k == "" {
			continue
		}
		if c.Sandbox.Env == nil {
			c.Sandbox.Env = map[string]string{}
		}
		c.Sandbox.Env[k] = strings.TrimSpace(v)
	}
}

func env(key string) string { return os.Getenv(key) }

func applyStorageEnv(c *Config) {
	b := &c.SandboxBackup
	for key, dst := range map[string]*string{
		"GRASP_SANDBOX_BACKUP_DIR":           &b.LocalDir,
		"GRASP_STORAGE_S3_ENDPOINT":          &c.Storage.S3.Endpoint,
		"GRASP_STORAGE_S3_REGION":            &c.Storage.S3.Region,
		"GRASP_STORAGE_S3_BUCKET":            &c.Storage.S3.Bucket,
		"GRASP_STORAGE_S3_PREFIX":            &c.Storage.S3.Prefix,
		"GRASP_STORAGE_S3_ACCESS_KEY_ID":     &c.Storage.S3.AccessKeyID,
		"GRASP_STORAGE_S3_SECRET_ACCESS_KEY": &c.Storage.S3.SecretAccessKey,
	} {
		if v := env(key); v != "" {
			*dst = v
		}
	}
	if v := env("GRASP_SANDBOX_BACKUP_MAX_BYTES"); v != "" {
		b.MaxBytes, _ = strconv.ParseInt(v, 10, 64)
	}
	if v := env("GRASP_SANDBOX_BACKUP_KEEP"); v != "" {
		b.Keep, _ = strconv.Atoi(v)
	}
	if v := env("GRASP_STORAGE_S3_PATH_STYLE"); v != "" {
		c.Storage.S3.PathStyle, _ = strconv.ParseBool(v)
	}
}

// validateBucket fails startup on a half-configured bucket instead of
// silently keeping archives on local disk.
func validateBucket(s S3Config) error {
	if !s.Enabled() {
		if s.Endpoint != "" || s.AccessKeyID != "" || s.SecretAccessKey != "" || s.Region != "" || s.Prefix != "" || s.PathStyle {
			return fmt.Errorf("storage.s3 requires bucket when endpoint or credentials are set")
		}
		return nil
	}
	if strings.ContainsAny(s.Bucket, "/\\\r\n") {
		return fmt.Errorf("storage.s3.bucket must be a bucket name")
	}
	if s.AccessKeyID == "" || s.SecretAccessKey == "" {
		return fmt.Errorf("storage.s3 requires access_key_id and secret_access_key")
	}
	if s.Endpoint != "" {
		u, err := url.Parse(strings.TrimSpace(s.Endpoint))
		if err != nil || u.Hostname() == "" || !previewexpose.HTTPScheme(u.Scheme).Valid() ||
			u.User != nil || u.RawQuery != "" || u.Fragment != "" || (u.Path != "" && u.Path != "/") {
			return fmt.Errorf("storage.s3.endpoint must be an HTTP(S) origin")
		}
	}
	return nil
}

func applyEngineEnv(engine *EngineConfig) {
	if v := env("GRASP_MAX_CONCURRENT_TURNS"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil {
			n = -1
		}
		engine.MaxConcurrentTurns = n
	}

	if v := env("GRASP_PROFILES_ROOT"); v != "" {
		engine.ProfilesRoot = v
	}
}

func envInt(key string) int {
	if v := env(key); v != "" {
		if n, err := strconv.Atoi(v); err == nil {
			return n
		}
	}
	return 0
}

// SharedAgentRoot derives the shared-config root next to profiles
// (data/profiles → data/shared-agent).
func (c EngineConfig) SharedAgentRoot() string {
	profilesRoot := strings.TrimSpace(c.ProfilesRoot)
	if profilesRoot == "" {
		profilesRoot = "data/profiles"
	}
	return filepath.Join(filepath.Dir(profilesRoot), "shared-agent")
}
