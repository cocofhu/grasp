package config

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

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

func TestDatabaseDriverSelection(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.yaml")
	for _, tc := range []struct {
		name, driver, dsn string
		want              DatabaseDriver
	}{
		{"default", "", "", DatabaseDriverPostgres},
		{"reject SQLite", "sqlite", "", DatabaseDriverUnset},
		{"MySQL", "mysql", "user:pass@tcp(db:3306)/grasp", DatabaseDriverMySQL},
		{"PostgreSQL URI", "postgres", "postgresql://user@db/grasp", DatabaseDriverPostgres},
		{"PostgreSQL keywords", " Postgres ", "host=db dbname=grasp", DatabaseDriverPostgres},
		{"default Postgres driver", "", "postgres://user@db/grasp", DatabaseDriverPostgres},
		{"default PostgreSQL driver", "", "postgresql://user@db/grasp", DatabaseDriverPostgres},
		{"default keyword driver", "", "host=db dbname=grasp", DatabaseDriverPostgres},
		{"SQLite with DSN", "sqlite", "postgresql://user@db/grasp", DatabaseDriverUnset},
		{"MySQL without DSN", "mysql", "", DatabaseDriverUnset},
		{"PostgreSQL without DSN", "postgres", "   ", DatabaseDriverUnset},
		{"unknown driver", "other", "", DatabaseDriverUnset},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("GRASP_DB_DRIVER", tc.driver)
			t.Setenv("GRASP_DB_DSN", tc.dsn)
			cfg, err := parse(path)
			if tc.want == DatabaseDriverUnset {
				if err == nil || !strings.Contains(err.Error(), "database.driver") ||
					(strings.TrimSpace(tc.dsn) != "" && strings.Contains(err.Error(), tc.dsn)) {
					t.Fatalf("expected a driver error without connection details, got %v", err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			dsn := tc.dsn
			if dsn == "" {
				dsn = "postgresql://grasp@127.0.0.1:15432/grasp?sslmode=disable"
			}
			if cfg.Database.Driver != tc.want || cfg.Database.DSN != dsn {
				t.Fatalf("unexpected configuration for driver %q", cfg.Database.Driver)
			}
		})
	}
}

func TestDatabaseDriverValidatesMergedConfig(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.yaml")
	if err := os.WriteFile(path, []byte("database:\n  dsn: postgres://user@db/grasp\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("GRASP_DB_DSN", "")
	t.Setenv("GRASP_DB_DRIVER", "")
	if cfg, err := parse(path); err != nil || cfg.Database.Driver != DatabaseDriverPostgres || cfg.Database.DSN != "postgres://user@db/grasp" {
		t.Fatalf("default PostgreSQL driver with YAML DSN: %v", err)
	}
	if err := os.WriteFile(path, []byte("database:\n  path: /tmp/unsupported.db\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := parse(path); err == nil {
		t.Fatal("accepted a file database")
	}
}

func TestSetDefaults(t *testing.T) {
	c := &Config{}
	setDefaults(c)

	if c.Server.Port != 8080 {
		t.Errorf("default port = %d, want 8080", c.Server.Port)
	}
	if c.Database.Driver != DatabaseDriverPostgres || c.Database.DSN == "" {
		t.Error("missing PostgreSQL default")
	}
	if c.Sandbox.MaxSandboxes != 15 {
		t.Errorf("default max sandboxes = %d, want 15", c.Sandbox.MaxSandboxes)
	}
	if c.Storage.S3.Bucket != "" {
		t.Error("default object store must be local")
	}
	if c.Sandbox.ChatIdleTimeoutSeconds != 1200 {
		t.Errorf("default idle timeout = %d, want 1200", c.Sandbox.ChatIdleTimeoutSeconds)
	}
	if c.Server.MCPListen != ":8094" {
		t.Fatalf("default mcp_listen = %q", c.Server.MCPListen)
	}
	want := "http://host.docker.internal:8094"
	if c.Server.MCPAdvertise != want {
		t.Errorf("default mcp_advertise = %q, want %q", c.Server.MCPAdvertise, want)
	}
}

func TestMCPAdvertiseDefaultTrimsInput(t *testing.T) {
	cases := []struct {
		in, want string
	}{
		{"http://spa.example.com", "http://spa.example.com"},
		{"  http://host.docker.internal:8080  ", "http://host.docker.internal:8080"},
		{"", "http://host.docker.internal:8094"},
	}
	for _, tc := range cases {
		c := &Config{Server: ServerConfig{Port: 8080, MCPAdvertise: tc.in}}
		setDefaults(c)
		if got := c.Server.MCPAdvertise; got != tc.want {
			t.Errorf("MCPAdvertise for %q = %q, want %q", tc.in, got, tc.want)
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
	if err := applyEnvOverrides(c); err != nil {
		t.Fatal(err)
	}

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
	c := &Config{Sandbox: SandboxConfig{DefaultPool: "keep"}}
	t.Setenv("GRASP_SANDBOX_DEFAULT_POOL", "")
	if err := applyEnvOverrides(c); err != nil {
		t.Fatal(err)
	}
	if c.Sandbox.DefaultPool != "keep" {
		t.Errorf("empty env overwrote default: %q", c.Sandbox.DefaultPool)
	}
}

func TestLoadRoundTripPriority(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.yaml")
	yamlBody := `
server:
  port: 6000
database:
  dsn: "postgresql://grasp@db/grasp"
sandbox:
  max_sandboxes: 9
  pools: [{id: file, control_url: http://file.test, api_key: file_key}]
`
	if err := os.WriteFile(path, []byte(yamlBody), 0o644); err != nil {
		t.Fatal(err)
	}
	// env wins over file for port + the gateway secret.
	t.Setenv("GRASP_PORT", "7777")
	t.Setenv("GRASP_SANDBOX_POOLS", `[{"id":"env","control_url":"https://env.test","api_key":"env_key"}]`)

	if err := Load(path); err != nil {
		t.Fatalf("Load: %v", err)
	}
	c := GetConfig()
	if c.Server.Port != 7777 {
		t.Errorf("env should win for port: %d", c.Server.Port)
	}
	if c.Sandbox.Pools[0].APIKey != "env_key" {
		t.Errorf("env should win for gateway key: %q", c.Sandbox.Pools[0].APIKey)
	}
	if c.Database.DSN != "postgresql://grasp@db/grasp" {
		t.Error("file DSN lost")
	}
	if c.Sandbox.MaxSandboxes != 9 {
		t.Errorf("file max sandboxes lost: %d", c.Sandbox.MaxSandboxes)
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
					t.Fatalf("sandbox.%s accepted %s outside installation credentials", field, key)
				}
			}
			t.Setenv("GRASP_SANDBOX_ENV", key+"=synthetic-key")
			if _, err := parse(filepath.Join(dir, "missing.yaml")); err == nil {
				t.Fatalf("GRASP_SANDBOX_ENV accepted %s outside installation credentials", key)
			}
		})
	}
}
func TestCodexLoginConfigFromYAMLEnvAndDefaults(t *testing.T) {
	for _, k := range []string{"GRASP_CODEX_LOGIN_REFRESH_LEAD", "GRASP_CODEX_LOGIN_CHECK_INTERVAL", "GRASP_CODEX_LOGIN_AUTH_BASE_URL"} {
		t.Setenv(k, "")
	}
	c := &Config{}
	if c.CodexLogin.CodexRefreshLead() != 96*time.Hour || c.CodexLogin.CodexCheckInterval() != 10*time.Minute || c.CodexLogin.CodexAuthBaseURL() != "https://auth.openai.com" {
		t.Fatalf("defaults %v %v %q", c.CodexLogin.CodexRefreshLead(), c.CodexLogin.CodexCheckInterval(), c.CodexLogin.CodexAuthBaseURL())
	}
	path := filepath.Join(t.TempDir(), "config.yaml")
	if err := os.WriteFile(path, []byte("codex_login:\n  refresh_lead: 5d\n  check_interval: 1m\n  auth_base_url: https://mirror.example/\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	c, err := parse(path)
	if err != nil {
		t.Fatal(err)
	}
	if c.CodexLogin.CodexRefreshLead() != 120*time.Hour || c.CodexLogin.CodexCheckInterval() != time.Minute || c.CodexLogin.CodexAuthBaseURL() != "https://mirror.example" {
		t.Fatalf("yaml %v %v %q", c.CodexLogin.CodexRefreshLead(), c.CodexLogin.CodexCheckInterval(), c.CodexLogin.CodexAuthBaseURL())
	}
	t.Setenv("GRASP_CODEX_LOGIN_REFRESH_LEAD", "48h")
	t.Setenv("GRASP_CODEX_LOGIN_CHECK_INTERVAL", "bogus")
	t.Setenv("GRASP_CODEX_LOGIN_AUTH_BASE_URL", "http://127.0.0.1:9")
	if c, err = parse(path); err != nil {
		t.Fatal(err)
	}
	if c.CodexLogin.CodexRefreshLead() != 48*time.Hour || c.CodexLogin.CodexCheckInterval() != 10*time.Minute || c.CodexLogin.CodexAuthBaseURL() != "http://127.0.0.1:9" {
		t.Fatalf("env %v %v %q", c.CodexLogin.CodexRefreshLead(), c.CodexLogin.CodexCheckInterval(), c.CodexLogin.CodexAuthBaseURL())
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

func TestDatabasePoolLimit(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.yaml")
	for _, bad := range []string{"zero", "0", "-1"} {
		t.Setenv("GRASP_DB_MAX_OPEN_CONNS", bad)
		if _, err := parse(path); err == nil {
			t.Fatalf("accepted %q", bad)
		}
	}
	t.Setenv("GRASP_DB_MAX_OPEN_CONNS", "13")
	cfg, err := parse(path)
	if err != nil || cfg.Database.MaxOpenConns != 13 {
		t.Fatalf("pool limit %v", err)
	}
}

func TestTenantTurnLimit(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.yaml")
	for _, bad := range []string{"invalid", "-1"} {
		t.Setenv("GRASP_MAX_CONCURRENT_TURNS", bad)
		if _, err := parse(path); err == nil {
			t.Fatalf("accepted %q", bad)
		}
	}
	t.Setenv("GRASP_MAX_CONCURRENT_TURNS", "12")
	cfg, err := parse(path)
	if err != nil || cfg.Engine.MaxConcurrentTurns != 12 {
		t.Fatalf("turn limit %v", err)
	}
}

func TestClusterRequiresNetworkDatabaseAndSharedKey(t *testing.T) {
	path := filepath.Join(t.TempDir(), "server.yaml")
	t.Setenv("GRASP_CLUSTER", "invalid")
	if _, err := parse(path); err == nil {
		t.Fatal("invalid flag accepted")
	}
	t.Setenv("GRASP_CLUSTER", "true")
	t.Setenv("GRASP_DB_DRIVER", "sqlite")
	t.Setenv("GRASP_SECRETS_KEY", "")
	if _, err := parse(path); err == nil {
		t.Fatal("cluster used sqlite")
	}
	t.Setenv("GRASP_DB_DRIVER", "postgres")
	t.Setenv("GRASP_SECRETS_KEY", "configured")
	t.Setenv("GRASP_DB_DSN", "")
	if _, err := parse(path); err == nil {
		t.Fatal("cluster accepted an implicit local database")
	}
	t.Setenv("GRASP_SECRETS_KEY", "")
	t.Setenv("GRASP_DB_DSN", "postgres://localhost/grasp")
	if _, err := parse(path); err == nil {
		t.Fatal("cluster used an implicit key")
	}
	t.Setenv("GRASP_SECRETS_KEY", "configured")
	if c, err := parse(path); err != nil || !c.Server.Cluster {
		t.Fatalf("cluster: %v", err)
	}
}

func TestDeploymentExamples(t *testing.T) {
	t.Setenv("GRASP_STORAGE_S3_BUCKET", "test")
	t.Setenv("GRASP_STORAGE_S3_ACCESS_KEY_ID", "test")
	t.Setenv("GRASP_STORAGE_S3_SECRET_ACCESS_KEY", "test")
	for _, env := range []string{"GRASP_DB_DRIVER", "GRASP_CLUSTER", "GRASP_SECRETS_KEY", "GRASP_DB_DSN", "GRASP_TENANT_ID", "GRASP_DB_MAX_OPEN_CONNS", "GRASP_MAX_CONCURRENT_TURNS", "GRASP_DEPLOYMENT_MODE", "GRASP_SANDBOX_POOLS", "GRASP_SANDBOX_DEFAULT_POOL"} {
		t.Setenv(env, "")
	}
	example := func(name string) string { return filepath.Join("..", "..", "..", "deploy", name+".yaml") }
	single, err := parse(example("single"))
	if err != nil || single.Server.Cluster || single.Database.Driver != DatabaseDriverPostgres || single.Engine.MaxConcurrentTurns != 2 {
		t.Fatalf("single example: %v", err)
	}
	if _, err := parse(example("cluster")); err == nil {
		t.Fatal("cluster boot without secrets")
	}
	t.Setenv("GRASP_DB_DSN", "postgres://localhost/grasp")
	t.Setenv("GRASP_SECRETS_KEY", "injected")
	multi, err := parse(example("cluster"))
	if err != nil || !multi.Server.Cluster || multi.Database.Driver != DatabaseDriverPostgres || multi.Database.MaxOpenConns != 12 || multi.Engine.MaxConcurrentTurns != 8 {
		t.Fatalf("cluster example: %v", err)
	}
}
