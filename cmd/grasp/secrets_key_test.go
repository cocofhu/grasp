package main

import (
	"encoding/base64"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// start.sh relies on scripts/ensure-secrets-key.sh to write one stable key into .env.
func TestEnsureSecretsKeyScriptWritesStableKey(t *testing.T) {
	bash, err := exec.LookPath("bash")
	if err != nil {
		t.Skip("bash not available")
	}
	script, err := filepath.Abs("../../scripts/ensure-secrets-key.sh")
	if err != nil {
		t.Fatal(err)
	}
	envFile := filepath.Join(t.TempDir(), ".env")
	if err := os.WriteFile(envFile, []byte("GRASP_PORT=8080\nGRASP_SECRETS_KEY=\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	run := func() string {
		out, err := exec.Command(bash, script, envFile).Output()
		if err != nil {
			t.Fatalf("script: %v", err)
		}
		return strings.TrimSpace(string(out))
	}
	first := run()
	raw, err := base64.StdEncoding.DecodeString(first)
	if err != nil || len(raw) != 32 {
		t.Fatalf("generated key %q is not base64 of 32 bytes", first)
	}
	if second := run(); second != first {
		t.Fatalf("second run = %q, want the existing key %q", second, first)
	}
	b, _ := os.ReadFile(envFile)
	if n := strings.Count(string(b), "GRASP_SECRETS_KEY="); n != 1 {
		t.Fatalf(".env has %d GRASP_SECRETS_KEY lines:\n%s", n, b)
	}
	if !strings.Contains(string(b), "GRASP_SECRETS_KEY="+first+"\n") || !strings.Contains(string(b), "GRASP_PORT=8080") {
		t.Fatalf(".env not updated in place:\n%s", b)
	}
}
