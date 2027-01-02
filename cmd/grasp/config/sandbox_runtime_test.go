package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestSandboxRuntimeConfig(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.yaml")
	if err := os.WriteFile(path, []byte("sandbox:\n  sandbox_create_timeout_seconds: 1800\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("GRASP_SANDBOX_MEMORY_MB", "2048")
	t.Setenv("GRASP_SANDBOX_RUNTIME_BUNDLE", "  /opt/runtime.tgz  ")
	t.Setenv("GRASP_SANDBOX_CREATE_TIMEOUT_SEC", "2100")
	cfg, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Sandbox.MemoryMB != 2048 || cfg.SandboxRuntimeBundle() != "/opt/runtime.tgz" || cfg.SandboxCreateTimeout() != 35*time.Minute {
		t.Fatal("sandbox environment overrides did not take precedence")
	}

	t.Setenv("GRASP_SANDBOX_MEMORY_MB", "invalid")
	if _, err := Load(path); err == nil || !strings.Contains(err.Error(), "GRASP_SANDBOX_MEMORY_MB") {
		t.Fatalf("expected memory validation error, got %v", err)
	}
	t.Setenv("GRASP_SANDBOX_MEMORY_MB", "")
	t.Setenv("GRASP_SANDBOX_RUNTIME_BUNDLE", "")
	t.Setenv("GRASP_SANDBOX_CREATE_TIMEOUT_SEC", "")
	next, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if next.Sandbox.MemoryMB != 0 || next.SandboxRuntimeBundle() != DefaultSandboxRuntimeBundle || next.SandboxCreateTimeout() != 30*time.Minute {
		t.Fatal("clearing the overrides did not restore the file settings and default bundle")
	}
}
