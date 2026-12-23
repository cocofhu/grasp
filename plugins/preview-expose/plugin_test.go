package previewexpose

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/cocofhu/grasp/internal/config"
	"github.com/cocofhu/grasp/kernel/registry"
	"github.com/cocofhu/grasp/plugins/preview-expose/api"
)

func TestRegisterRejectsInvalidExposure(t *testing.T) {
	if _, err := Register(registry.Env{}, Inputs{}); err == nil {
		t.Fatal("accepted missing configuration")
	}
	cfg := &config.Config{}
	cfg.Preview.Expose.Strategy = "direct"
	if _, err := Register(registry.Env{}, Inputs{Config: cfg}); err == nil {
		t.Fatal("invalid strategy")
	}
}

func selectedPolicy(t *testing.T, cfg *config.Config) api.Selector {
	t.Helper()
	out, err := Register(registry.Env{}, Inputs{Config: cfg})
	if err != nil {
		t.Fatal(err)
	}
	return out.Selector
}

func TestPreviewExposeConfigAndEnv(t *testing.T) {
	before := config.GetConfig()
	t.Cleanup(func() { config.StoreConfig(before) })

	t.Run("subdomain base url from env; retired alias ignored", func(t *testing.T) {
		t.Setenv("GRASP_SANDBOX_RUNNERS", `[{id: test, api_key: fixture}]`)
		t.Setenv("GRASP_PUBLIC_ADVERTISE", "http://grasp.example.com")
		t.Setenv("GRASP_PREVIEW_ADVERTISE", "http://alias.other-site.com")
		path := filepath.Join(t.TempDir(), "config.yaml")
		cfg, err := config.Reload(path)
		if err != nil {
			t.Fatalf("parse: %v", err)
		}
		first := selectedPolicy(t, cfg)
		if cfg.Preview.Expose.Subdomain.BaseURL != "" || first.For(t.Context(), "test", true).Name() != "none" {
			t.Fatalf("retired alias applied: base=%q strategy=%s", cfg.Preview.Expose.Subdomain.BaseURL, first.For(t.Context(), "test", true).Name())
		}
		t.Setenv("GRASP_PREVIEW_EXPOSE_SUBDOMAIN_BASE_URL", "http://primary.other-site.com")
		cfg, err = config.Reload(path)
		if err != nil {
			t.Fatalf("parse override: %v", err)
		}
		if first.For(t.Context(), "test", true).Name() != api.StrategyNone {
			t.Fatal("reload changed the running policy")
		}
		second := selectedPolicy(t, cfg)
		if cfg.Preview.Expose.Subdomain.BaseURL != "http://primary.other-site.com" || second.For(t.Context(), "test", true).Name() != "subdomain" {
			t.Fatalf("env base = %q strategy=%s", cfg.Preview.Expose.Subdomain.BaseURL, second.For(t.Context(), "test", true).Name())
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
		cfg, err := config.Reload(path)
		if err != nil {
			t.Fatalf("parse valid multi-runner: %v", err)
		}
		pol := selectedPolicy(t, cfg)
		if pol.For(t.Context(), "test", true).Name() != "subdomain" {
			t.Fatalf("test = %s, want subdomain", pol.For(t.Context(), "test", true).Name())
		}
		if pol.For(t.Context(), "e2b", true).Name() != "subdomain" {
			t.Fatalf("e2b = %s, want subdomain", pol.For(t.Context(), "e2b", true).Name())
		}

		// Reject direct exposure for a Runner.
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
		if _, err := config.Reload(path); err == nil {
			t.Fatal("expected direct exposure for a Runner to fail")
		}
		if config.GetConfig() != cfg {
			t.Fatal("failed reload replaced the running snapshot")
		}
	})
}
