package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRunnerValidation(t *testing.T) {
	pool := RunnerConfig{ID: "local", ControlURL: "http://gateway.test", APIKeyEnv: "GRASP_RUNNER_SECRET"}
	for _, cfg := range []SandboxConfig{
		{}, {Runners: []RunnerConfig{pool, pool}, DefaultRunner: "local"},
		{Runners: []RunnerConfig{pool}, DefaultRunner: "other"},
		{Runners: []RunnerConfig{pool, {ID: "other", ControlURL: "http://gateway.test", APIKeyEnv: "POOL"}}},
		{Runners: []RunnerConfig{{ID: "bad/format", ControlURL: "http://gateway.test", APIKeyEnv: "POOL"}}},
		{Runners: []RunnerConfig{{ID: "missing", ControlURL: "http://gateway.test"}}},
		{Runners: []RunnerConfig{{ID: "both", ControlURL: "http://gateway.test", APIKey: "one", APIKeyEnv: "POOL"}}},
		{Runners: []RunnerConfig{{ID: "injection", ControlURL: "http://gateway.test", APIKey: "x\ny"}}},
	} {
		if cfg.ValidateRunners() == nil {
			t.Error("invalid runner configuration accepted")
		}
	}
	for _, key := range []string{"GRASP_GATEWAY_ADDR", "GRASP_SANDBOX_GATEWAYS", "GRASP_SANDBOX_DEFAULT_GATEWAY", "GRASP_SANDBOX_PRIVATE_ENDPOINTS"} {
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
	raw, err := os.ReadFile("../../../deploy/grasp/config.example.yaml")
	if err != nil {
		t.Fatal(err)
	}
	var cfg Config
	if err := decode(raw, &cfg); err != nil {
		t.Fatal(err)
	}
	setDefaults(&cfg)
	if err := cfg.Sandbox.ValidateRunners(); err != nil {
		t.Fatal(err)
	}
}

func TestPerPoolControlConfiguration(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.yaml")
	t.Setenv("GRASP_SANDBOX_DEFAULT_RUNNER", "east")
	t.Setenv("GRASP_SANDBOX_RUNNERS", `[{id: east, control_url: http://east:8090, api_key_env: EAST_KEY}, {id: west, control_url: https://west, ca_file: west.pem, api_key_env: WEST_KEY}]`)
	cfg, err := parse(path)
	if err != nil {
		t.Fatal(err)
	}
	pools := cfg.Sandbox.Runners
	if len(pools) != 2 || pools[0].ControlURL != "http://east:8090" || pools[0].CAFile != "" || pools[1].ControlURL != "https://west" || pools[1].CAFile != "west.pem" {
		t.Fatal("per-pool controls were not preserved")
	}
	t.Setenv("GRASP_SANDBOX_RUNNERS", `[{id: east, control_url: http://east:8090, api_key_env: EAST_KEY}, {id: west, api_key_env: WEST_KEY}]`)
	if _, err := parse(path); err == nil || !strings.Contains(err.Error(), "west") || !strings.Contains(err.Error(), "control_url") {
		t.Fatalf("missing pool diagnostic: %v", err)
	}
}
