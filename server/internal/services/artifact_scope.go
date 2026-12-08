package services

import (
	agentapi "github.com/cocofhu/grasp/internal/agentcatalog/api"
	"github.com/cocofhu/grasp/internal/mcp"
	"github.com/cocofhu/grasp/internal/models"

	"gorm.io/gorm"
)

// SandboxScopes authorizes artifact MCP namespaces owned by a resident Solo
// sandbox rather than a workflow run. The token is the one stored on the
// sandbox row. The sandbox needs its Agent and must still be the one its
// session points at; starting and stopping count as live because the agent
// initializes MCP before the session is running and may still write while a
// backup runs.
func SandboxScopes(db *gorm.DB, agents agentapi.Getter) mcp.ScopeSource {
	return func(runID string) (string, bool, bool) {
		var row models.Sandbox
		if db.Select("id", "token", "purpose", "status", "thread_id", "profile").
			Where("run_id = ? AND purpose = ?", runID, models.SandboxPurposeSolo).
			Order("id desc").First(&row).Error != nil {
			return "", false, false
		}
		if row.Status == models.SandboxStatusError {
			return row.Token, false, true
		}
		if agents != nil {
			if _, ok := agents.Get(row.Profile); !ok {
				return row.Token, false, true
			}
		}
		var sessions int64
		if db.Model(&models.SoloSession{}).
			Where("id = ? AND sandbox_id = ? AND agent_name = ? AND status IN ?", row.ThreadID, row.ID, row.Profile,
				[]models.SoloStatus{models.SoloStatusStarting, models.SoloStatusRunning, models.SoloStatusStopping}).
			Count(&sessions).Error != nil {
			return row.Token, false, true
		}
		return row.Token, sessions > 0, true
	}
}
