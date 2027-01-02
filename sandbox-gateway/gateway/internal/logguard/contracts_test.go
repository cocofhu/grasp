//go:build race

package logguard

import (
	"os/exec"
	"testing"
)

// Gateway-only changes do not schedule the Server jobs. Validate the same
// source policy and require the Gateway and shared link contracts here.
func TestGatewayLoggingContracts(t *testing.T) {
	cmd := exec.CommandContext(t.Context(), "python3", "-B", "check-logging.py", "--race", "--gateway-only")
	cmd.Dir = "../../../../internal/logguard"
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("logging contracts: %v\n%s", err, out)
	}
	t.Logf("%s", out)
}
