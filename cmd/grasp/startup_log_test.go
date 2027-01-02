package main

import (
	"context"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"
)

// Exercise the real fatal path used by scripts/startup_probe.py, including
// process-wide error redaction and the nonzero exit status.
func TestServerStartupLog(t *testing.T) {
	const marker = "synthetic-private-setting"
	if os.Getenv("GRASP_SANDBOX_RUNNERS") == marker {
		os.Args = []string{"grasp", "old.json"}
		main()
		os.Exit(0)
	}
	dir := t.TempDir()
	if err := os.WriteFile(dir+"/old.json", []byte("{}"), 0o600); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestServerStartupLog$")
	cmd.Dir = dir
	cmd.Env = []string{"GRASP_SANDBOX_RUNNERS=" + marker}
	out, err := cmd.CombinedOutput()
	if err == nil || cmd.ProcessState == nil || cmd.ProcessState.ExitCode() != 1 || !strings.Contains(string(out), "GRASP_SANDBOX_RUNNERS has been removed") ||
		strings.Contains(string(out), marker) {
		t.Fatal("expected rejection with a migration hint and no setting value")
	}
}
