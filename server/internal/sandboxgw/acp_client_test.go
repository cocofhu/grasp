package sandboxgw

import (
	"testing"

	"github.com/cocofhu/grasp/internal/lang"
)

// testBridgePassword is the fixture sent by the gateway manager tests.
const testBridgePassword = "test-bridge-pw"

func TestSandboxACPUsesLanguage(t *testing.T) {
	if got := (&Sandbox{}).ACP(lang.EN).Language(); got != lang.EN {
		t.Fatalf("ACP() language = %q", got)
	}
}
