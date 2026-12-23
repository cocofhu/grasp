package sandboxops

import (
	"gorm.io/gorm"

	agentapi "github.com/cocofhu/grasp/plugins/agent/catalog/api"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/sessionstate"
	conversationrecords "github.com/cocofhu/grasp/plugins/conversation/records/api/storage"
	mcp "github.com/cocofhu/grasp/plugins/mcp/host"
	"github.com/cocofhu/grasp/plugins/sandbox/records/api/sandboxstate"
	sandboxrecords "github.com/cocofhu/grasp/plugins/sandbox/records/api/storage"
)

// SessionScopeSource verifies the individual bearer and its project on every request.
func SessionScopeSource(db *gorm.DB, agents agentapi.Getter) mcp.ScopeSource {
	residents, sessions := sandboxrecords.NewRecords(db), conversationrecords.NewRecords(db)
	return func(sessionID string) (string, bool, bool) {
		row, err := sessions.Load(sessionID)
		if err != nil {
			return "", false, false
		}
		if row.Status != sessionstate.Running || row.ToolToken == "" || row.ChatID == "" {
			return "", false, true
		}
		sb, err := residents.Get(row.SandboxID)
		if err != nil || sb.Status != sandboxstate.SandboxStatusRunning || sb.CleanupPending || !sb.OwnedBy(row.UserID) || sb.ProjectID != row.ProjectID {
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
