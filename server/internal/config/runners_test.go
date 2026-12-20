package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRunnerValidation(t *testing.T) {
	pool := RunnerConfig{ID: "local", APIKeyEnv: "GRASP_RUNNER_SECRET"}
	for _, cfg := range []SandboxConfig{
		{}, {Runners: []RunnerConfig{pool, pool}, DefaultRunner: "local"},
		{Runners: []RunnerConfig{pool}, DefaultRunner: "other"},
		{Runners: []RunnerConfig{pool, {ID: "other", APIKeyEnv: "POOL"}}},
		{Runners: []RunnerConfig{{ID: "bad/format", APIKeyEnv: "POOL"}}},
		{Runners: []RunnerConfig{{ID: "missing"}}},
		{Runners: []RunnerConfig{{ID: "both", APIKey: "one", APIKeyEnv: "POOL"}}},
		{Runners: []RunnerConfig{{ID: "injection", APIKey: "x\ny"}}},
	} {
		if cfg.ValidateRunners() == nil {
			t.Error("invalid runner configuration accepted")
		}
	}
	for _, key := range []string{"GRASP_SANDBOX_GATEWAYS", "GRASP_SANDBOX_DEFAULT_GATEWAY", "GRASP_SANDBOX_PRIVATE_ENDPOINTS"} {
		t.Run(key, func(t *testing.T) {
			t.Setenv(key, "old")
			if _, err := parse(filepath.Join(t.TempDir(), "config.yaml")); err == nil || !strings.Contains(err.Error(), key) {
				t.Fatal("retired configuration accepted")
			}
		})
	}
}
func TestPreviewExposeConfigAndEnv(t *testing.T) {
	t.Run("subdomain base url from env; retired alias ignored", func(t *testing.T) {
		t.Setenv("GRASP_SANDBOX_RUNNERS", `[{id: test, api_key: fixture}]`)
		t.Setenv("GRASP_PUBLIC_ADVERTISE", "http://grasp.example.com")
		t.Setenv("GRASP_PREVIEW_ADVERTISE", "http://alias.other-site.com")
		path := filepath.Join(t.TempDir(), "config.yaml")
		cfg, err := parse(path)
		if err != nil {
			t.Fatalf("parse: %v", err)
		}
		if cfg.Preview.Expose.Subdomain.BaseURL != "" || cfg.PreviewExposePolicy().For(t.Context(), "test", true).Name() != "none" {
			t.Fatalf("retired alias applied: base=%q strategy=%s", cfg.Preview.Expose.Subdomain.BaseURL, cfg.PreviewExposePolicy().For(t.Context(), "test", true).Name())
		}
		t.Setenv("GRASP_PREVIEW_EXPOSE_SUBDOMAIN_BASE_URL", "http://primary.other-site.com")
		cfg, err = parse(path)
		if err != nil {
			t.Fatalf("parse override: %v", err)
		}
		if cfg.Preview.Expose.Subdomain.BaseURL != "http://primary.other-site.com" || cfg.PreviewExposePolicy().For(t.Context(), "test", true).Name() != "subdomain" {
			t.Fatalf("env base = %q strategy=%s", cfg.Preview.Expose.Subdomain.BaseURL, cfg.PreviewExposePolicy().For(t.Context(), "test", true).Name())
		}
	})

	t.Run("per-runner preview_expose and validation", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "config.yaml")
		yamlBody := `
server:
  public_advertise: https://grasp.example.com
  deployment_mode: production
preview:
  expose:
    strategy: auto
    subdomain:
      base_url: https://shared.other-site.com
sandbox:
  default_runner: test
  runners:
    - id: test
      api_key_env: K8S_KEY
    - id: e2b
      api_key_env: E2B_KEY
      preview_expose:
        strategy: subdomain
        subdomain:
          base_url: https://e2b.third-site.com
`
		if err := os.WriteFile(path, []byte(yamlBody), 0600); err != nil {
			t.Fatal(err)
		}
		cfg, err := parse(path)
		if err != nil {
			t.Fatalf("parse valid multi-runner: %v", err)
		}
		pol := cfg.PreviewExposePolicy()
		if pol.For(t.Context(), "test", true).Name() != "subdomain" {
			t.Fatalf("test = %s, want subdomain", pol.For(t.Context(), "test", true).Name())
		}
		if pol.For(t.Context(), "e2b", true).Name() != "subdomain" {
			t.Fatalf("e2b = %s, want subdomain", pol.For(t.Context(), "e2b", true).Name())
		}

		// Reject gateway transport with explicit direct.
		badYAML := `
server:
  public_advertise: http://grasp.example.com
sandbox:
  runners:
    - id: e2b
      api_key: secret
      preview_expose:
        strategy: direct
`
		if err := os.WriteFile(path, []byte(badYAML), 0600); err != nil {
			t.Fatal(err)
		}
		if _, err := parse(path); err == nil {
			t.Fatal("expected gateway transport with direct strategy to fail")
		}
	})
}

func TestGatewayConfigUsesOneStrictDocument(t *testing.T) {
	t.Setenv("GRASP_SANDBOX_RUNNERS", "")
	t.Setenv("GRASP_SANDBOX_DEFAULT_RUNNER", "")
	path := filepath.Join(t.TempDir(), "config.yaml")
	for _, raw := range []string{
		"sandbox: {runners: []}", "sandbox: {gateways: []}", "sandbox: {private_endpoints: true}",
		"sandbox: {runners: [{id: local, api_key_env: KEY, transport: runner}]}", "sandbox: {runners: [{id: local, api_key_env: KEY, url: http://localhost}]}",

		"sandbox: {runners: [{id: local, url: http://localhost, transport: direct, unknown: true}]}",
		"sandbox: {unrecognized_url: http://localhost}",
		"sandbox: {}\n---\nsandbox: {}",
	} {
		if err := os.WriteFile(path, []byte(raw), 0600); err != nil {
			t.Fatal(err)
		}
		if _, err := parse(path); err == nil {
			t.Fatalf("accepted ambiguous configuration %s", raw)
		}
	}
	if err := os.WriteFile(path, []byte("{}"), 0600); err != nil {
		t.Fatal(err)
	}
	for _, raw := range []string{"[]", "null", "[{id: local, url: http://localhost, transport: direct, extra: true}]"} {
		t.Setenv("GRASP_SANDBOX_RUNNERS", raw)
		if _, err := parse(path); err == nil {
			t.Fatalf("accepted invalid environment configuration %s", raw)
		}
	}
}

func TestPublishedConfigurationExample(t *testing.T) {
	raw, err := os.ReadFile("../../config.example.yaml")
	if err != nil {
		t.Fatal(err)
	}
	var cfg Config
	if err := decodeConfig(raw, &cfg); err != nil {
		t.Fatal(err)
	}
	setDefaults(&cfg)
	if err := cfg.Sandbox.ValidateRunners(); err != nil {
		t.Fatal(err)
	}
}
