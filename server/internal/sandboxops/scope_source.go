package sandboxops

import (
	agentapi "github.com/cocofhu/grasp/internal/agentcatalog/api"
	"github.com/cocofhu/grasp/internal/mcp"
	"github.com/cocofhu/grasp/internal/models"
	sandboxrecords "github.com/cocofhu/grasp/internal/sandbox"
	"github.com/cocofhu/grasp/internal/solo"
	"gorm.io/gorm"
)

// SoloScopeSource resolves the resident token and its current Solo owner.
// Starting and stopping sessions participate while the Agent initializes or
// saves the workspace.
func SoloScopeSource(db *gorm.DB, agents agentapi.Getter) mcp.ScopeSource {
	residents, sessions := sandboxrecords.NewRecords(db), solo.NewRecords(db)
	return func(runID string) (string, bool, bool) {
		row, err := residents.SoloScopeBinding(runID)
		if err != nil {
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
		return row.Token, sessions.HoldsMCPScope(row.ThreadID, row.ID, row.Profile), true
	}
}
