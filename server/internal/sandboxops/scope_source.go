package sandboxops

import (
	sandboxrecords "github.com/cocofhu/grasp/internal/sandbox/api/storage"

	agentapi "github.com/cocofhu/grasp/internal/agentcatalog/api"
	"github.com/cocofhu/grasp/internal/mcp"
	"github.com/cocofhu/grasp/internal/models"

	solo "github.com/cocofhu/grasp/internal/solo/api/storage"
	"gorm.io/gorm"
)

// SessionScopeSource verifies the individual bearer and its project on every request.
func SessionScopeSource(db *gorm.DB, agents agentapi.Getter) mcp.ScopeSource {
	residents, sessions := sandboxrecords.NewRecords(db), solo.NewRecords(db)
	return func(sessionID string) (string, bool, bool) {
		row, err := sessions.Load(sessionID)
		if err != nil {
			return "", false, false
		}
		if row.Status != models.SoloStatusRunning || row.ToolToken == "" || row.ChatID == "" {
			return "", false, true
		}
		sb, err := residents.Get(row.SandboxID)
		if err != nil || sb.Status != models.SandboxStatusRunning || sb.CleanupPending || !sb.OwnedBy(row.UserID) || *sb.ProjectID != row.ProjectID {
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
