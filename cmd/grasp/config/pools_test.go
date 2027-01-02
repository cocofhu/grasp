package config

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRunnerValidation(t *testing.T) {
	pool := PoolConfig{ID: "local", ControlURL: "http://gateway.test", APIKeyEnv: "GRASP_GATEWAY_SECRET"}
	for _, cfg := range []SandboxConfig{
		{}, {Pools: []PoolConfig{pool, pool}, DefaultPool: "local"},
		{Pools: []PoolConfig{pool}, DefaultPool: "other"},
		{Pools: []PoolConfig{pool, {ID: "other", ControlURL: "http://gateway.test", APIKeyEnv: "POOL"}}},
		{Pools: []PoolConfig{{ID: "bad/format", ControlURL: "http://gateway.test", APIKeyEnv: "POOL"}}},
		{Pools: []PoolConfig{{ID: "missing", ControlURL: "http://gateway.test"}}},
		{Pools: []PoolConfig{{ID: "both", ControlURL: "http://gateway.test", APIKey: "one", APIKeyEnv: "POOL"}}},
		{Pools: []PoolConfig{{ID: "injection", ControlURL: "http://gateway.test", APIKey: "x\ny"}}},
	} {
		if cfg.ValidatePools() == nil {
			t.Error("invalid runner configuration accepted")
		}
	}
	for _, key := range []string{"GRASP_GATEWAY_ADDR", "GRASP_SANDBOX_GATEWAYS", "GRASP_SANDBOX_DEFAULT_GATEWAY", "GRASP_SANDBOX_PRIVATE_ENDPOINTS", "GRASP_SANDBOX_RUNNERS", "GRASP_SANDBOX_DEFAULT_RUNNER"} {
		t.Run(key, func(t *testing.T) {
			t.Setenv(key, "old")
			if _, err := Load(filepath.Join(t.TempDir(), "config.yaml")); err == nil || !strings.Contains(err.Error(), key) {
				t.Fatal("retired configuration accepted")
			}
		})
	}
}
func TestPoolConfigUsesOneStrictDocument(t *testing.T) {
	t.Setenv("GRASP_SANDBOX_POOLS", "")
	t.Setenv("GRASP_SANDBOX_DEFAULT_POOL", "")
	path := filepath.Join(t.TempDir(), "config.yaml")
	for _, raw := range []string{
		"sandbox: {gateways: []}", "sandbox: {runners: []}", "sandbox: {pools: []}", "sandbox: {private_endpoints: true}",
		"sandbox: {pools: [{id: local, api_key_env: KEY, transport: runner}]}", "sandbox: {pools: [{id: local, api_key_env: KEY, url: http://localhost}]}",

		"sandbox: {pools: [{id: local, url: http://localhost, transport: direct, unknown: true}]}",
		"sandbox: {unrecognized_url: http://localhost}",
		"sandbox: {}\n---\nsandbox: {}",
	} {
		if err := os.WriteFile(path, []byte(raw), 0600); err != nil {
			t.Fatal(err)
		}
		if _, err := Load(path); err == nil {
			t.Fatalf("accepted ambiguous configuration %s", raw)
		}
	}
	if err := os.WriteFile(path, []byte("{}"), 0600); err != nil {
		t.Fatal(err)
	}
	for _, raw := range []string{"[]", "null", "[{id: local, url: http://localhost, transport: direct, extra: true}]"} {
		t.Setenv("GRASP_SANDBOX_POOLS", raw)
		if _, err := Load(path); err == nil {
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
	if err := cfg.Sandbox.ValidatePools(); err != nil {
		t.Fatal(err)
	}
}

func TestPerPoolControlConfiguration(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.yaml")
	t.Setenv("GRASP_SANDBOX_DEFAULT_POOL", "east")
	t.Setenv("GRASP_SANDBOX_POOLS", `[{id: east, control_url: http://east:8090, api_key_env: EAST_KEY}, {id: west, control_url: https://west, ca_file: west.pem, api_key_env: WEST_KEY}]`)
	cfg, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	pools := cfg.Sandbox.Pools
	if len(pools) != 2 || pools[0].ControlURL != "http://east:8090" || pools[0].CAFile != "" || pools[1].ControlURL != "https://west" || pools[1].CAFile != "west.pem" {
		t.Fatal("per-pool controls were not preserved")
	}
	t.Setenv("GRASP_SANDBOX_POOLS", `[{id: east, control_url: http://east:8090, api_key_env: EAST_KEY}, {id: west, api_key_env: WEST_KEY}]`)
	if _, err := Load(path); err == nil || !strings.Contains(err.Error(), "west") || !strings.Contains(err.Error(), "control_url") {
		t.Fatalf("missing pool diagnostic: %v", err)
	}
}

func TestLoadFailureReason(t *testing.T) {
	const hint = "GRASP_SANDBOX_RUNNERS has been removed, configure GRASP_SANDBOX_POOLS"
	t.Setenv("GRASP_SANDBOX_RUNNERS", "synthetic-private-setting")
	_, err := Load(filepath.Join(t.TempDir(), "config.yaml"))
	if got := LoadFailureReason(fmt.Errorf("private prefix: %w", err)); got != hint {
		t.Fatalf("unexpected migration hint %q", got)
	}
	if got := LoadFailureReason(errors.New(hint + ": private suffix")); got != "invalid_configuration" {
		t.Fatal("an untrusted error supplied a startup hint")
	}
}
