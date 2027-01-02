//go:build race

package logguard

import (
	"os/exec"
	"testing"
)

// The required server-rest matrix includes this package. Reuse its race
// build cache and verify actual test results, including Gateway-only events
// when the shared catalog is the only file changed.
func TestServerLoggingContracts(t *testing.T) {
	for _, args := range [][]string{{"-B", "test-check-logging.py"}, {"-B", "check-logging.py", "--race"}} {
		cmd := exec.CommandContext(t.Context(), "python3", args...)
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("logging contracts: %v\n%s", err, out)
		}
		t.Logf("%s", out)
	}
}
