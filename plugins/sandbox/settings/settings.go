// Package settings owns sandbox deployment options and their environment overrides.
package settings

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	source "github.com/cocofhu/grasp/kernel/config"
	"github.com/cocofhu/grasp/plugins/agent/credentials/api/envauth"
)

// SandboxConfig has no image setting: the gateway owns its default image and
// environment profiles (GET /api/v1/capabilities).
type SandboxConfig struct {
	// SSHKeyPath is the read-only deployment key for sandbox data-plane access.
	SSHKeyPath string `yaml:"ssh_key_path"`
	// Pools are stable, named connections. DefaultPool affects creates
	// only; existing opaque sandbox IDs retain their original connection.
	Pools       []PoolConfig `yaml:"pools"`
	DefaultPool string       `yaml:"default_pool"`
	// OpenCodeCatalogURL overrides where the OpenCode model catalog is read from
	// (models.dev by default). Point it at a mirror when egress is restricted.
	OpenCodeCatalogURL string `yaml:"opencode_catalog_url"`
	// Env is the vendor-neutral set of environment variables injected into
	// every sandbox container.
	Env map[string]string `yaml:"env"`
	// AcpEnv is the vendor-neutral map of ACP backend options merged into
	// every sandbox container's environment (after Env).
	AcpEnv map[string]string `yaml:"acp_env"`
	// ChatIdleTimeoutSeconds is the Agent no-activity limit: the sandbox bridge
	// ends a turn that has shown no output, CPU or IO for this long (after one
	// resume). 0 = default 1200.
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
	// trees (rules/skills/mcp.json) are staged before pool delivery / SSH
	// inject into the sandbox. Empty = OS temp dir.
	WorkDir string `yaml:"work_dir"`
	// RuntimeBundle is the sandbox runtime bundle (.tgz from
	// scripts/build-sandbox-runtime.sh) served to every sandbox. Empty =
	// DefaultSandboxRuntimeBundle, where the server image ships it.
	RuntimeBundle string `yaml:"runtime_bundle"`
}

// DefaultSandboxRuntimeBundle is where deploy/grasp/Dockerfile places the bundle.
const DefaultSandboxRuntimeBundle = "/app/sandbox-runtime/sandbox-runtime.tgz"

// SandboxRuntimeBundle is the configured runtime bundle path, or the default.
func (c SandboxConfig) SandboxRuntimeBundle() string {
	if v := strings.TrimSpace(c.RuntimeBundle); v != "" {
		return v
	}
	return DefaultSandboxRuntimeBundle
}

// SandboxMemoryTrim returns the idle E2B guest trim schedule; idleAfter <= 0
// means disabled.
func (c SandboxConfig) SandboxMemoryTrim() (idleAfter, interval time.Duration, minCacheMiB int) {
	return time.Duration(c.MemoryTrimIdleMinutes) * time.Minute,
		time.Duration(c.MemoryTrimIntervalMinutes) * time.Minute, c.MemoryTrimMinCacheMB
}

// ChatIdleTimeout returns the per-turn idle (no-activity) window as a duration.
func (c SandboxConfig) ChatIdleTimeout() time.Duration {
	return time.Duration(c.ChatIdleTimeoutSeconds) * time.Second
}

// SandboxCreateTimeout returns how long Create waits for the gateway to report
// a running sandbox.
func (c SandboxConfig) SandboxCreateTimeout() time.Duration {
	return time.Duration(c.CreateTimeoutSeconds) * time.Second
}

// RemovedSettingError holds only a retired key from the fixed list below.
// Neither the supplied value nor a parser error may enter the startup hint.
type RemovedSettingError struct{ key string }

func (e *RemovedSettingError) Error() string {
	return e.key + " has been removed, configure GRASP_SANDBOX_POOLS"
}

func (c *SandboxConfig) ApplyEnv(env source.Env, decode func([]byte, any) error) error {
	for _, key := range []string{"GRASP_GATEWAY_ADDR", "GRASP_SANDBOX_GATEWAYS", "GRASP_SANDBOX_DEFAULT_GATEWAY", "GRASP_SANDBOX_PRIVATE_ENDPOINTS", "GRASP_SANDBOX_RUNNERS", "GRASP_SANDBOX_DEFAULT_RUNNER"} {
		if env(key) != "" {
			return &RemovedSettingError{key: key}
		}
	}
	if value := env("GRASP_SANDBOX_MEMORY_MB"); value != "" {
		n, err := strconv.Atoi(value)
		if err != nil {
			return fmt.Errorf("GRASP_SANDBOX_MEMORY_MB must be an integer")
		}
		c.MemoryMB = n
	}

	if value := env("GRASP_SANDBOX_POOLS"); value != "" {
		var pools []PoolConfig
		if err := decode([]byte(value), &pools); err != nil || len(pools) == 0 {
			return fmt.Errorf("GRASP_SANDBOX_POOLS requires a nonempty list of gateway pools")
		}
		c.Pools = pools
	}
	if v := env("GRASP_SANDBOX_DEFAULT_POOL"); v != "" {
		c.DefaultPool = v
	}
	if v := env("GRASP_OPENCODE_CATALOG_URL"); v != "" {
		c.OpenCodeCatalogURL = v
	}
	if v := env("GRASP_SANDBOX_ENV"); v != "" {
		c.mergeEnvList(v)
	}
	if value := env("GRASP_CHAT_IDLE_SEC"); value != "" {
		seconds, err := strconv.Atoi(value)
		if err != nil {
			return fmt.Errorf("GRASP_CHAT_IDLE_SEC must be an integer: %w", err)
		}
		c.ChatIdleTimeoutSeconds = seconds
	}
	if v := env.Int("GRASP_SANDBOX_CREATE_TIMEOUT_SEC"); v != 0 {
		c.CreateTimeoutSeconds = v
	}
	if v := env.Int("GRASP_SANDBOX_MEMORY_TRIM_IDLE_MIN"); v != 0 {
		c.MemoryTrimIdleMinutes = v
	}
	if v := env.Int("GRASP_SANDBOX_MEMORY_TRIM_INTERVAL_MIN"); v != 0 {
		c.MemoryTrimIntervalMinutes = v
	}
	if v := env.Int("GRASP_SANDBOX_MEMORY_TRIM_MIN_CACHE_MB"); v != 0 {
		c.MemoryTrimMinCacheMB = v
	}
	if v := env("GRASP_SANDBOX_WORK_DIR"); v != "" {
		c.WorkDir = v
	}
	if v := env("GRASP_SANDBOX_SSH_KEY_PATH"); v != "" {
		c.SSHKeyPath = v
	}
	if v := env("GRASP_SANDBOX_RUNTIME_BUNDLE"); v != "" {
		c.RuntimeBundle = v
	}
	return nil
}

func (c *SandboxConfig) SetDefaults() {
	if len(c.Pools) == 1 && c.DefaultPool == "" {
		c.DefaultPool = c.Pools[0].ID
	}
	c.mergeAcpEnv()
	if c.ChatIdleTimeoutSeconds == 0 {
		c.ChatIdleTimeoutSeconds = 1200
	}
	if c.CreateTimeoutSeconds == 0 {
		c.CreateTimeoutSeconds = 1200
	}
	if c.IdleTTLMinutes == 0 {
		c.IdleTTLMinutes = 360
	}
	if c.MemoryTrimIdleMinutes == 0 {
		c.MemoryTrimIdleMinutes = 10
	}
	if c.MemoryTrimIntervalMinutes <= 0 {
		c.MemoryTrimIntervalMinutes = 30
	}
	if c.MemoryTrimMinCacheMB <= 0 {
		c.MemoryTrimMinCacheMB = 1024
	}
	if c.MaxSandboxes == 0 {
		c.MaxSandboxes = 15
	}
}

// Validate checks gateway pools and prevents sandbox-wide credentials.
func (c SandboxConfig) Validate() error {
	if err := c.validateDurations(); err != nil {
		return err
	}
	if c.MaxSandboxes < 0 {
		return fmt.Errorf("sandbox.max_sandboxes cannot be negative")
	}
	if c.IdleTTLMinutes < 0 {
		return fmt.Errorf("sandbox.idle_ttl_minutes cannot be negative")
	}
	if c.ChatIdleTimeoutSeconds < 0 {
		return fmt.Errorf("sandbox.chat_idle_timeout_seconds cannot be negative")
	}
	if c.MemoryMB < 0 || (c.MemoryMB > 0 && c.MemoryMB < 1024) {
		return fmt.Errorf("sandbox.sandbox_memory_mb must be 0 (follow gateway) or at least 1024 MiB")
	}
	// Offline commands may omit sandbox configuration. Starting the Server
	// always requires a nonempty list in NewConfiguredGatewayClient.
	if c.Pools != nil || c.DefaultPool != "" {
		if err := c.ValidatePools(); err != nil {
			return err
		}
	}
	for field, env := range map[string]map[string]string{"sandbox.env": c.Env, "sandbox.acp_env": c.AcpEnv} {
		for k := range env {
			if envauth.IsSecretEnvKey(k) {
				return fmt.Errorf("%s: %s must be configured as an installation credential", field, k)
			}
		}
	}
	return nil
}

// Validate before converting configuration values to time.Duration. An
// overflowing negative trim delay could otherwise turn trimming back on.
func (c SandboxConfig) validateDurations() error {
	for _, field := range []struct {
		name  string
		value int
		unit  time.Duration
	}{
		{"idle_ttl_minutes", c.IdleTTLMinutes, time.Minute},
		{"memory_trim_idle_minutes", c.MemoryTrimIdleMinutes, time.Minute},
		{"memory_trim_interval_minutes", c.MemoryTrimIntervalMinutes, time.Minute},
		{"chat_idle_timeout_seconds", c.ChatIdleTimeoutSeconds, time.Second},
		{"sandbox_create_timeout_seconds", c.CreateTimeoutSeconds, time.Second},
	} {
		limit := (1<<63 - 1) / field.unit
		if int64(field.value) > int64(limit) || int64(field.value) < -int64(limit) {
			return fmt.Errorf("sandbox.%s exceeds the supported duration range", field.name)
		}
	}
	return nil
}

func (c *SandboxConfig) mergeAcpEnv() {
	if c.AcpEnv == nil {
		return
	}
	if c.Env == nil {
		c.Env = map[string]string{}
	}
	for k, v := range c.AcpEnv {
		if strings.TrimSpace(k) == "" {
			continue
		}
		c.Env[k] = v
	}
}

// mergeEnvList parses a "K=V,K2=V2" list and merges it into Sandbox.Env (the
// generic, vendor-neutral env injected into every sandbox).
func (c *SandboxConfig) mergeEnvList(list string) {
	for pair := range strings.SplitSeq(list, ",") {
		pair = strings.TrimSpace(pair)
		if pair == "" {
			continue
		}
		k, v, ok := strings.Cut(pair, "=")
		k = strings.TrimSpace(k)
		if !ok || k == "" {
			continue
		}
		if c.Env == nil {
			c.Env = map[string]string{}
		}
		c.Env[k] = strings.TrimSpace(v)
	}
}

// Config supplies startup settings for sandbox launches.
type Config struct {
	Sandbox      SandboxConfig
	BackupKeep   int
	MCPAdvertise Endpoint
}

// Endpoint supplies the current sandbox-reachable control plane URL.
type Endpoint func() string

func (source Endpoint) URL() string {
	if source == nil {
		return ""
	}
	return strings.TrimRight(strings.TrimSpace(source()), "/")
}
