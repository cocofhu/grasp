package sandboxops

import (
	agentapi "github.com/cocofhu/grasp/internal/agentcatalog/api"
	"github.com/cocofhu/grasp/internal/mcp"
	"github.com/cocofhu/grasp/internal/models"
	sandboxrecords "github.com/cocofhu/grasp/internal/sandbox"
	"github.com/cocofhu/grasp/internal/solo"
	"gorm.io/gorm"
)

// SoloScopeSource verifies the individual bearer and its project on every request.
func SoloScopeSource(db *gorm.DB, agents agentapi.Getter) mcp.ScopeSource {
	residents, sessions := sandboxrecords.NewRecords(db), solo.NewRecords(db)
	return func(runID string) (string, bool, bool) {
		row, err := sessions.Load(runID)
		if err != nil {
			return "", false, false
		}
		if row.Status != models.SoloStatusRunning || row.ToolToken == "" || row.ChatID == "" {
			return "", false, true
		}
		sb, err := residents.Get(row.SandboxID)
		if err != nil || sb.Status != models.SandboxStatusRunning || sb.CleanupPending || sb.ProjectID == nil || *sb.ProjectID != row.ProjectID || sb.ProjectOwner != row.UserID {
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
