package main

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"sandbox-gateway/internal/dbtest"
)

func TestMainRejectsPreviousDatabaseBeforeOpeningE2BState(t *testing.T) {
	if filename := os.Getenv("GRASP_GATEWAY_STARTUP_TEST_CONFIG"); filename != "" {
		os.Args = []string{"sandbox-gateway", "-config", filename}
		main()
		os.Exit(0)
	}
	dir := t.TempDir()
	_, db := dbtest.Postgres(t)
	if _, err := db.Exec(t.Context(), "CREATE TABLE previous (id INTEGER PRIMARY KEY)"); err != nil {
		t.Fatal(err)
	}
	state := filepath.Join(dir, "previous-state")
	if err := os.Mkdir(state, 0700); err != nil {
		t.Fatal(err)
	}
	journal := filepath.Join(state, "old-guest.json")
	if err := os.WriteFile(journal, []byte("previous recovery journal"), 0600); err != nil {
		t.Fatal(err)
	}
	filename := filepath.Join(dir, "gateway.json")
	input := (`{"driver":"e2b","e2b":{"apiURL":"https://api.example","apiKey":"synthetic-provider-key","templates":{"approved-image":{"templateID":"prepared-template","cpuCores":2,"memoryMB":3072,"diskGi":20}}}}`)
	if err := os.WriteFile(filename, []byte(input), 0600); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestMainRejectsPreviousDatabaseBeforeOpeningE2BState$")
	cmd.Env = append(os.Environ(), "GRASP_RUNNER_ID=local", "GRASP_RUNNER_SERVERS=https://example.com", "SBGW_API_KEYS="+strings.Repeat("x", 40), "GRASP_GATEWAY_STARTUP_TEST_CONFIG="+filename)
	output, err := cmd.CombinedOutput()
	if err == nil || !strings.Contains(string(output), "an empty sandbox-gateway database is required") {
		t.Fatalf("startup did not reject the previous database: %v, %s", err, output)
	}
	if _, err := os.Stat(filepath.Join(state, ".lock")); !os.IsNotExist(err) {
		t.Fatal("startup touched the previous recovery state")
	}
}

func TestDefaultConfigPathUsesMountedFileOnly(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "config.yaml")
	if got := defaultConfigPath(file); got != "" {
		t.Fatalf("missing file selected: %q", got)
	}
	if got := defaultConfigPath(dir); got != "" {
		t.Fatalf("directory selected: %q", got)
	}
	if err := os.WriteFile(file, []byte("driver: docker\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := defaultConfigPath(file); got != file {
		t.Fatalf("mounted file ignored: %q", got)
	}
}

func TestDockerDoesNotAcceptSharedControl(t *testing.T) {
	for _, tc := range []struct {
		driver, addr, redis string
		ok                  bool
	}{
		{"docker", "", "", true},
		{"docker", ":8090", "", false},
		{"docker", "", "redis://localhost", false},
		{"kubernetes", ":8090", "redis://localhost", true},
		{"e2b", ":8090", "redis://localhost", true},
	} {
		if err := validateControlMode(tc.driver, tc.addr, tc.redis); (err == nil) != tc.ok {
			t.Errorf("control mode %+v: %v", tc, err)
		}
	}
}
