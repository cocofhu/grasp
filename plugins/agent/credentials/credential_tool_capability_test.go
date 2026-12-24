package credential_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/cocofhu/grasp/plugins/agent/api/grants"
	"github.com/cocofhu/grasp/plugins/agent/credentials/api/envauth"
	"github.com/cocofhu/grasp/plugins/agent/modelconfig/api/toolpolicy"
)

func TestCredentialToolPlatformCapabilityMatchesRouting(t *testing.T) {
	ids := []string{"", "unknown-platform", "claude-code", "Cursor", "CODEX"}
	for _, capability := range toolpolicy.Capabilities() {
		id := string(capability.ToolID)
		ids = append(ids, id, " "+id+"\t", strings.ToUpper(id))
	}
	for _, id := range ids {
		capability, found := toolpolicy.CapabilityFor(id)
		want := found && slices.Contains(capability.Modes, string(grants.AgentModelModePlatform))
		if got := envauth.AllowsPlatformToolAuth(id); got != want {
			t.Errorf("platform capability %q = %v, want %v", id, got, want)
		}
	}
}
