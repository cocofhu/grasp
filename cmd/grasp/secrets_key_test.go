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

func TestPostgresCredentialsArePrivateAndStable(t *testing.T) {
	for _, binary := range []string{"bash", "openssl"} {
		if _, err := exec.LookPath(binary); err != nil {
			t.Skipf("%s not available", binary)
		}
	}
	filename := filepath.Join(t.TempDir(), "postgres.env")
	generate := func() error {
		return exec.Command("bash", "../../deploy/postgres/credentials.sh", filename).Run()
	}
	read := func() string {
		t.Helper()
		data, err := os.ReadFile(filename)
		if err != nil {
			t.Fatal(err)
		}
		return string(data)
	}
	if err := generate(); err != nil {
		t.Fatal(err)
	}
	if info, err := os.Stat(filename); err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("database credentials must be private: %v", err)
	}
	initial := read()
	values := map[string]bool{}
	for _, role := range []string{"ADMIN", "SERVER", "GATEWAY"} {
		prefix := "GRASP_PG_" + role + "_PASSWORD="
		var password string
		for _, line := range strings.Split(initial, "\n") {
			if strings.HasPrefix(line, prefix) {
				password = strings.TrimPrefix(line, prefix)
			}
		}
		if len(password) != 64 || values[password] {
			t.Fatalf("missing or duplicate password for %s", role)
		}
		values[password] = true
	}
	if err := generate(); err != nil || read() != initial {
		t.Fatalf("credentials changed on restart: %v", err)
	}
	partial := strings.Split(initial, "\n")[0] + "\n"
	if err := os.WriteFile(filename, []byte(partial), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := generate(); err == nil || read() != partial {
		t.Fatal("incomplete credentials must fail without replacing existing passwords")
	}
}
