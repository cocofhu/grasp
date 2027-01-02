package main

import (
	"context"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"
)

// Verify the actual process output consumed by the deployment probe.
func TestGatewayStartupLog(t *testing.T) {
	const marker = "synthetic-private-address"
	if os.Getenv("SBGW_CONTROL_ADDR") == marker {
		os.Args = []string{"gateway", "-config="}
		main()
		os.Exit(0)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestGatewayStartupLog$")
	cmd.Dir = t.TempDir()
	cmd.Env = []string{
		"SBGW_REDIS_URL=redis://unused.invalid", "SBGW_API_KEYS=" + strings.Repeat("x", 64),
		"SBGW_CONTROL_ADDR=" + marker,
	}
	out, err := cmd.CombinedOutput()
	if err == nil || cmd.ProcessState == nil || cmd.ProcessState.ExitCode() != 1 || !strings.Contains(string(out), "SBGW_CONTROL_ADDR requires") ||
		strings.Contains(string(out), marker) {
		t.Fatal("expected rejection with a control listener hint and no supplied address")
	}
}
