package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/cocofhu/grasp/internal/config/source"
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
	raw, err := os.ReadFile("../../server/config.example.yaml")
	if err != nil {
		t.Fatal(err)
	}
	var cfg Config
	if err := source.Decode(raw, &cfg); err != nil {
		t.Fatal(err)
	}
	setDefaults(&cfg)
	if err := cfg.Sandbox.ValidateRunners(); err != nil {
		t.Fatal(err)
	}
}
