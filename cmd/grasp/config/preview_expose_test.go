package config_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/cocofhu/grasp/cmd/grasp/config"
	previewtypes "github.com/cocofhu/grasp/plugins/mcp/api/preview"
	"github.com/cocofhu/grasp/plugins/preview"
	previewsettings "github.com/cocofhu/grasp/plugins/preview/settings"
)

func selectedPolicy(t *testing.T, cfg *config.Config) func(string) string {
	t.Helper()
	policy, _, err := preview.NewPolicy(config.NewBootstrap(t.Context(), cfg).Preview)
	if err != nil {
		t.Fatal(err)
	}
	return func(runner string) string {
		t.Helper()
		rec := previewtypes.PreviewPort{SessionID: "chat", Port: 3000}
		if _, degraded, err := policy.Addresses(runner, true).Bind(t.Context(), &rec, previewtypes.PreviewPort{}, "/"); err != nil || degraded {
			t.Fatalf("bind preview: degraded=%v err=%v", degraded, err)
		}
		return rec.ExposeStrategy
	}
}

func TestPreviewExposeConfigAndEnv(t *testing.T) {
	before := config.GetConfig()
	t.Cleanup(func() { config.StoreConfig(before) })

	t.Run("subdomain base url from env; retired alias ignored", func(t *testing.T) {
		t.Setenv("GRASP_SANDBOX_RUNNERS", `[{id: test, control_url: http://test.local, api_key: fixture}]`)
		t.Setenv("GRASP_PUBLIC_ADVERTISE", "http://grasp.example.com")
		t.Setenv("GRASP_PREVIEW_ADVERTISE", "http://alias.other-site.com")
		path := filepath.Join(t.TempDir(), "config.yaml")
		cfg, err := config.Reload(path)
		if err != nil {
			t.Fatalf("parse: %v", err)
		}
		first := selectedPolicy(t, cfg)
		if cfg.Preview.Expose.Subdomain.BaseURL != "" || first("test") != "none" {
			t.Fatalf("retired alias applied: base=%q strategy=%s", cfg.Preview.Expose.Subdomain.BaseURL, first("test"))
		}
		t.Setenv("GRASP_PREVIEW_EXPOSE_SUBDOMAIN_BASE_URL", "http://primary.other-site.com")
		cfg, err = config.Reload(path)
		if err != nil {
			t.Fatalf("parse override: %v", err)
		}
		if first("test") != previewsettings.StrategyNone {
			t.Fatal("reload changed the running policy")
		}
		second := selectedPolicy(t, cfg)
		if cfg.Preview.Expose.Subdomain.BaseURL != "http://primary.other-site.com" || second("test") != "subdomain" {
			t.Fatalf("env base = %q strategy=%s", cfg.Preview.Expose.Subdomain.BaseURL, second("test"))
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
      control_url: https://k8s.local
      api_key_env: K8S_KEY
    - id: e2b
      control_url: https://e2b.local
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
		if pol("test") != "subdomain" {
			t.Fatalf("test = %s, want subdomain", pol("test"))
		}
		if pol("e2b") != "subdomain" {
			t.Fatalf("e2b = %s, want subdomain", pol("e2b"))
		}

		// Reject direct exposure for a Runner.
		badYAML := `
server:
  public_advertise: http://grasp.example.com
sandbox:
  runners:
    - id: e2b
      control_url: https://e2b.local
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
