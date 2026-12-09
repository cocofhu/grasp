package credential_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/cocofhu/grasp/internal/envauth"
	"github.com/cocofhu/grasp/internal/modelrouting"
	"github.com/cocofhu/grasp/internal/models"
)

func TestCredentialToolPlatformCapabilityMatchesRouting(t *testing.T) {
	ids := []string{"", "unknown-platform", "claude-code", "Cursor", "CODEX"}
	for _, capability := range modelrouting.Capabilities() {
		id := string(capability.ToolID)
		ids = append(ids, id, " "+id+"\t", strings.ToUpper(id))
	}
	for _, id := range ids {
		capability, found := modelrouting.CapabilityFor(id)
		want := found && slices.Contains(capability.Modes, string(models.AgentModelModePlatform))
		if got := envauth.AllowsPlatformToolAuth(id); got != want {
			t.Errorf("platform capability %q = %v, want %v", id, got, want)
		}
	}
}
