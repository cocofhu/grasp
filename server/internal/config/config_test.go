package config

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"
)

func TestWorkflowSessionExecutionDefaultsOn(t *testing.T) {
	t.Setenv("GRASP_SESSION_RUNS", "")
	path := filepath.Join(t.TempDir(), "grasp.yaml")
	read := func(want bool) {
		t.Helper()
		got, err := parse(path)
		if err != nil {
			t.Fatal(err)
		}
		if got.Engine.SessionRuns != want {
			t.Fatalf("engine.session_runs = %t, want %t", got.Engine.SessionRuns, want)
		}
	}
	read(true)
	if err := os.WriteFile(path, []byte("engine:\n  session_runs: false\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	read(false)
	t.Setenv("GRASP_SESSION_RUNS", "true")
	read(true)
	t.Setenv("GRASP_SESSION_RUNS", "false")
	read(false)
}

func TestTrustedProxyConfiguration(t *testing.T) {
	path := filepath.Join(t.TempDir(), "grasp.yaml")
	if err := os.WriteFile(path, []byte("server:\n  trusted_proxies: []\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("GRASP_TRUSTED_PROXIES", "")
	cfg, err := parse(path)
	if err != nil || len(cfg.Server.TrustedProxyRanges()) != 0 {
		t.Fatalf("could not disable forwarded client IP headers: %v", err)
	}
	t.Setenv("GRASP_TRUSTED_PROXIES", "192.0.2.10, 2001:db8:42::/64")
	cfg, err = parse(path)
	if err != nil || !slices.Equal(cfg.Server.TrustedProxyRanges(), []string{"192.0.2.10", "2001:db8:42::/64"}) {
		t.Fatalf("did not load the explicit proxy addresses: %v", err)
	}
	t.Setenv("GRASP_TRUSTED_PROXIES", "invalid-name")
	if _, err := parse(path); err == nil {
		t.Fatal("accepted an invalid proxy address")
	}
}

func TestDatabaseDriverDefaults(t *testing.T) {
	for _, tc := range []struct {
		name, driver, dsn, want string
	}{
		{"default", "", "", "sqlite"},
		{"legacy MySQL inference", "", "user:pass@tcp(db:3306)/grasp", "mysql"},
		{"Postgres URI", "", "postgres://user@db/grasp", "postgres"},
		{"PostgreSQL URI", "", " postgresql://user@db/grasp ", "postgres"},
		{"PostgreSQL keywords", " Postgres ", "host=db dbname=grasp", "postgres"},
		{"explicit SQLite", "sqlite", "postgresql://user@db/grasp", "sqlite"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cfg := Config{Database: DatabaseConfig{Driver: DatabaseDriver(tc.driver), DSN: tc.dsn}}
			setDefaults(&cfg)
			if string(cfg.Database.Driver) != tc.want {
				t.Fatalf("driver = %q, want %q", cfg.Database.Driver, tc.want)
			}
			if tc.want == "postgres" && cfg.SecretsKeyFile() != "" {
				t.Fatal("PostgreSQL must use a configured credential encryption key")
			}
		})
	}
}

func TestSetDefaults(t *testing.T) {
	c := &Config{}
	setDefaults(c)

	if c.Server.Port != 8080 {
		t.Errorf("default port = %d, want 8080", c.Server.Port)
	}
	if c.Database.Path != "grasp.db" {
		t.Errorf("default db = %q, want grasp.db", c.Database.Path)
	}
	if c.Sandbox.MaxSandboxes != 15 {
		t.Errorf("default max sandboxes = %d, want 15", c.Sandbox.MaxSandboxes)
	}
	if c.Engine.ProfilesRoot != "data/profiles" {
		t.Errorf("default profiles_root = %q", c.Engine.ProfilesRoot)
	}
	if c.Storage.Driver != "local" {
		t.Errorf("default storage.driver = %q", c.Storage.Driver)
	}
	if c.Storage.BlobsRoot != "data/blobs" {
		t.Errorf("default storage.blobs_root = %q", c.Storage.BlobsRoot)
	}
	if c.Sandbox.ChatIdleTimeoutSeconds != 1200 {
		t.Errorf("default idle timeout = %d, want 1200", c.Sandbox.ChatIdleTimeoutSeconds)
	}
	if c.AgentNodeHardCap() != 24*time.Hour {
		t.Errorf("default node hard cap = %s, want 24h", c.AgentNodeHardCap())
	}
	want := fmt.Sprintf("http://host.docker.internal:%d", c.Server.Port)
	if c.Server.MCPAdvertise != want {
		t.Errorf("default mcp_advertise = %q, want %q", c.Server.MCPAdvertise, want)
	}
}

func TestRewriteMisconfiguredMCPAdvertise(t *testing.T) {
	cases := []struct {
		in, want string
	}{
		{"http://spa.example.com", "http://spa.example.com"},
		{"  http://host.docker.internal:8080  ", "http://host.docker.internal:8080"},
		{"", ""},
	}
	for _, tc := range cases {
		if got := RewriteMisconfiguredMCPAdvertise(tc.in); got != tc.want {
			t.Errorf("RewriteMisconfiguredMCPAdvertise(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestSetDefaultsPreservesMCPAdvertise(t *testing.T) {
	c := &Config{Server: ServerConfig{Port: 8080, MCPAdvertise: "http://api.example.com"}}
	setDefaults(c)
	if c.Server.MCPAdvertise != "http://api.example.com" {
		t.Errorf("setDefaults mcp_advertise = %q, want unchanged", c.Server.MCPAdvertise)
	}
}

func TestEffectiveMCPAdvertiseUsesLiveConfig(t *testing.T) {
	prev := GetConfig()
	t.Cleanup(func() { StoreConfig(prev) })

	StoreConfig(nil)
	if got := EffectiveMCPAdvertise(); got != "" {
		t.Fatalf("nil config: got %q, want empty", got)
	}

	StoreConfig(&Config{Server: ServerConfig{MCPAdvertise: "http://api.example.com/mcp-base"}})
	if got := EffectiveMCPAdvertise(); got != "http://api.example.com/mcp-base" {
		t.Fatalf("EffectiveMCPAdvertise = %q", got)
	}
}

func TestResolveMCPAdvertiseFallsBack(t *testing.T) {
	prev := GetConfig()
	t.Cleanup(func() { StoreConfig(prev) })

	StoreConfig(nil)
	got := ResolveMCPAdvertise("http://api.example.com")
	if got != "http://api.example.com" {
		t.Fatalf("fallback: got %q", got)
	}
	if got := ResolveMCPAdvertise("http://host.docker.internal:8080"); got != "http://host.docker.internal:8080" {
		t.Fatalf("docker default broken: %q", got)
	}

	StoreConfig(&Config{Server: ServerConfig{MCPAdvertise: "http://live.example.com"}})
	if got := ResolveMCPAdvertise("http://should-not-use"); got != "http://live.example.com" {
		t.Fatalf("live wins: got %q", got)
	}
}

func TestApplyEnvOverrides(t *testing.T) {
	c := &Config{}
	t.Setenv("GRASP_PORT", "7000")
	t.Setenv("GRASP_SANDBOX_IMAGE", "env/img:1")
	applyEnvOverrides(c)

	if c.Server.Port != 7000 {
		t.Errorf("GRASP_PORT not applied: %d", c.Server.Port)
	}
}

func TestGitHubOAuthClientIDFromYAMLAndEnv(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.yaml")
	if err := os.WriteFile(path, []byte("github:\n  oauth_client_id: \" Ov23yaml \"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("GRASP_GITHUB_OAUTH_CLIENT_ID", "")
	c, err := parse(path)
	if err != nil {
		t.Fatal(err)
	}
	if got := c.GitHubOAuthClientID(); got != "Ov23yaml" {
		t.Fatalf("yaml client id=%q", got)
	}
	t.Setenv("GRASP_GITHUB_OAUTH_CLIENT_ID", "Ov23env")
	if c, err = parse(path); err != nil || c.GitHubOAuthClientID() != "Ov23env" {
		t.Fatalf("env did not win: %v %v", c, err)
	}
	if (*Config)(nil).GitHubOAuthClientID() != "" {
		t.Fatal("nil config must disable device login")
	}
}

func TestApplyEnvOverridesEmptyDoesNotOverwrite(t *testing.T) {
	c := &Config{Sandbox: SandboxConfig{GatewayAPIKey: "keep"}}
	t.Setenv("GRASP_SANDBOX_GATEWAY_API_KEY", "")
	applyEnvOverrides(c)
	if c.Sandbox.GatewayAPIKey != "keep" {
		t.Errorf("empty env overwrote gateway key: %q", c.Sandbox.GatewayAPIKey)
	}
}

func TestLoadRoundTripPriority(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.yaml")
	yamlBody := `
server:
  port: 6000
database:
  path: "/tmp/file.db"
sandbox:
  max_sandboxes: 9
  image: "file/img:1"
  gateway_api_key: "file_key"
  agent_chat_timeout_seconds: 120
  agent_node_hard_cap_hours: 6
`
	if err := os.WriteFile(path, []byte(yamlBody), 0o644); err != nil {
		t.Fatal(err)
	}
	// env wins over file for port + the gateway secret.
	t.Setenv("GRASP_PORT", "7777")
	t.Setenv("GRASP_SANDBOX_GATEWAY_API_KEY", "env_key")

	if err := Load(path); err != nil {
		t.Fatalf("Load: %v", err)
	}
	c := GetConfig()
	if c.Server.Port != 7777 {
		t.Errorf("env should win for port: %d", c.Server.Port)
	}
	if c.Sandbox.GatewayAPIKey != "env_key" {
		t.Errorf("env should win for gateway key: %q", c.Sandbox.GatewayAPIKey)
	}
	if c.Database.Path != "/tmp/file.db" {
		t.Errorf("file value lost: %q", c.Database.Path)
	}
	if c.Sandbox.MaxSandboxes != 9 {
		t.Errorf("file max sandboxes lost: %d", c.Sandbox.MaxSandboxes)
	}
	if got := c.AgentNodeHardCap(); got != 6*time.Hour {
		t.Errorf("AgentNodeHardCap() = %v, want 6h", got)
	}
	if got := c.ChatIdleTimeout(); got != 20*time.Minute {
		t.Errorf("ChatIdleTimeout() default = %v, want 20m", got)
	}
}

func TestLoadMissingFileUsesDefaults(t *testing.T) {
	// Missing file must NOT error — zero-config boot from env/defaults.
	path := filepath.Join(t.TempDir(), "does-not-exist.yaml")
	if err := Load(path); err != nil {
		t.Fatalf("Load missing file should not error: %v", err)
	}
	c := GetConfig()
	if c.Server.Port != 8080 {
		t.Errorf("missing-file boot lost defaults: port=%d", c.Server.Port)
	}
}

func TestReloadSwapsLiveConfig(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.yaml")
	if err := os.WriteFile(path, []byte("sandbox:\n  max_sandboxes: 2\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := Load(path); err != nil {
		t.Fatalf("Load: %v", err)
	}
	if got := GetConfig().Sandbox.MaxSandboxes; got != 2 {
		t.Fatalf("initial max runs = %d, want 2", got)
	}

	if err := os.WriteFile(path, []byte("sandbox:\n  max_sandboxes: 8\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	newCfg, err := Reload(path)
	if err != nil {
		t.Fatalf("Reload: %v", err)
	}
	if newCfg.Sandbox.MaxSandboxes != 8 {
		t.Errorf("reloaded max sandboxes = %d, want 8", newCfg.Sandbox.MaxSandboxes)
	}
	if GetConfig().Sandbox.MaxSandboxes != 8 {
		t.Errorf("Reload did not swap live config: %d", GetConfig().Sandbox.MaxSandboxes)
	}
}

func TestParseMalformedYAMLErrors(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.yaml")
	if err := os.WriteFile(path, []byte("server: [not-a-map\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := parse(path); err == nil {
		t.Fatal("expected error for malformed YAML, got nil")
	}
}

func TestParseRejectsSecretSandboxEnv(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.yaml")
	if err := os.WriteFile(path, []byte("sandbox:\n  env:\n    GITLAB_TOKEN: glpat\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := parse(path); err == nil {
		t.Fatal("expected error for secret key in sandbox.env, got nil")
	}
	t.Setenv("GRASP_SANDBOX_ENV", "CURSOR_API_KEY=x")
	if _, err := parse(filepath.Join(dir, "missing.yaml")); err == nil {
		t.Fatal("expected error for secret key in GRASP_SANDBOX_ENV, got nil")
	}
}

func TestParseRejectsDeepSeekSecretAliases(t *testing.T) {
	for _, key := range []string{"ACP_DEEPSEEK_API_KEY", "ACP_DEEPSEEK_HARNESS_API_KEY"} {
		t.Run(key, func(t *testing.T) {
			t.Setenv("GRASP_SANDBOX_ENV", "")
			dir := t.TempDir()
			path := filepath.Join(dir, "config.yaml")
			for _, field := range []string{"env", "acp_env"} {
				if err := os.WriteFile(path, []byte("sandbox:\n  "+field+":\n    "+key+": synthetic-key\n"), 0o600); err != nil {
					t.Fatal(err)
				}
				if _, err := parse(path); err == nil {
					t.Fatalf("sandbox.%s accepted %s outside workspace credentials", field, key)
				}
			}
			t.Setenv("GRASP_SANDBOX_ENV", key+"=synthetic-key")
			if _, err := parse(filepath.Join(dir, "missing.yaml")); err == nil {
				t.Fatalf("GRASP_SANDBOX_ENV accepted %s outside workspace credentials", key)
			}
		})
	}
}
func TestCodexLoginConfigFromYAMLEnvAndDefaults(t *testing.T) {
	for _, k := range []string{"GRASP_CODEX_LOGIN_REFRESH_LEAD", "GRASP_CODEX_LOGIN_CHECK_INTERVAL", "GRASP_CODEX_LOGIN_AUTH_BASE_URL"} {
		t.Setenv(k, "")
	}
	c := &Config{}
	if c.CodexRefreshLead() != 96*time.Hour || c.CodexCheckInterval() != 10*time.Minute || c.CodexAuthBaseURL() != "https://auth.openai.com" {
		t.Fatalf("defaults %v %v %q", c.CodexRefreshLead(), c.CodexCheckInterval(), c.CodexAuthBaseURL())
	}
	path := filepath.Join(t.TempDir(), "config.yaml")
	if err := os.WriteFile(path, []byte("codex_login:\n  refresh_lead: 5d\n  check_interval: 1m\n  auth_base_url: https://mirror.example/\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	c, err := parse(path)
	if err != nil {
		t.Fatal(err)
	}
	if c.CodexRefreshLead() != 120*time.Hour || c.CodexCheckInterval() != time.Minute || c.CodexAuthBaseURL() != "https://mirror.example" {
		t.Fatalf("yaml %v %v %q", c.CodexRefreshLead(), c.CodexCheckInterval(), c.CodexAuthBaseURL())
	}
	t.Setenv("GRASP_CODEX_LOGIN_REFRESH_LEAD", "48h")
	t.Setenv("GRASP_CODEX_LOGIN_CHECK_INTERVAL", "bogus")
	t.Setenv("GRASP_CODEX_LOGIN_AUTH_BASE_URL", "http://127.0.0.1:9")
	if c, err = parse(path); err != nil {
		t.Fatal(err)
	}
	if c.CodexRefreshLead() != 48*time.Hour || c.CodexCheckInterval() != 10*time.Minute || c.CodexAuthBaseURL() != "http://127.0.0.1:9" {
		t.Fatalf("env %v %v %q", c.CodexRefreshLead(), c.CodexCheckInterval(), c.CodexAuthBaseURL())
	}
}

func TestSandboxFollowsGatewayAndExplicitZeroClearsYAML(t *testing.T) {
	t.Setenv("GRASP_SANDBOX_MEMORY_MB", "")
	path := filepath.Join(t.TempDir(), "config.yaml")
	if err := os.WriteFile(path, []byte("sandbox: {}"), 0600); err != nil {
		t.Fatal(err)
	}
	c, err := parse(path)
	if err != nil || c.Sandbox.MemoryMB != 0 {
		t.Fatalf("gateway defaults overridden: %v", err)
	}
	if err := os.WriteFile(path, []byte("sandbox: {sandbox_memory_mb: 8192}"), 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("GRASP_SANDBOX_MEMORY_MB", "0")
	c, err = parse(path)
	if err != nil || c.Sandbox.MemoryMB != 0 {
		t.Fatal("explicit zero did not clear YAML override")
	}
	for _, value := range []string{"invalid", "-1", "512"} {
		t.Setenv("GRASP_SANDBOX_MEMORY_MB", value)
		if _, err := parse(path); err == nil {
			t.Fatal("invalid memory accepted")
		}
	}
}
