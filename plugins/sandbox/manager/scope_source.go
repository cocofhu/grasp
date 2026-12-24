package sandboxops

import (
	"context"
	"strings"

	"gorm.io/gorm"

	agentapi "github.com/cocofhu/grasp/plugins/agent/catalog/api"
	conversationapi "github.com/cocofhu/grasp/plugins/conversation/records/api"
	installationapi "github.com/cocofhu/grasp/plugins/identity/installation/api"
	mcp "github.com/cocofhu/grasp/plugins/mcp/host"
	"github.com/cocofhu/grasp/plugins/sandbox/records/api/sandboxstate"
	sandboxrecords "github.com/cocofhu/grasp/plugins/sandbox/records/api/storage"
)

// ResidentStores groups the sandbox database with the capabilities acquired
// from Conversation and Identity for the same installation.
type ResidentStores struct {
	DB       *gorm.DB
	Sessions conversationapi.ProjectSessions
	Capacity installationapi.CapacityPolicy
}

// SessionScopeSource verifies the individual bearer and its project on every request.
func SessionScopeSource(stores ResidentStores, agents agentapi.Getter) mcp.ScopeSource {
	residents := sandboxrecords.NewRecords(stores.DB)
	return func(sessionID string) (string, bool, bool) {
		row, err := stores.Sessions.ChatBinding(context.Background(), strings.TrimSpace(sessionID))
		if err != nil {
			return "", false, false
		}
		if !row.Running || row.ToolToken == "" || row.ChatID == "" {
			return "", false, true
		}
		sb, err := residents.GetOwned(context.Background(), row.SandboxID, row.UserID)
		if err != nil || sb.Status != sandboxstate.SandboxStatusRunning || sb.CleanupPending || sb.ProjectID != row.ProjectID {
			return "", false, true
		}
		if agents != nil {
			if _, ok := agents.Get(row.AgentName); !ok {
				return "", false, true
			}
		}
		return row.ToolToken, true, true
	}
}
