package sandboxops

import (
	"github.com/cocofhu/grasp/internal/lang"
	runmodule "github.com/cocofhu/grasp/internal/run"
	solomodule "github.com/cocofhu/grasp/internal/solo"
	"gorm.io/gorm"
)

// PreviewAgentLanguage returns the frozen language of the Agent serving a preview.
func PreviewAgentLanguage(db *gorm.DB, solo bool, threadID, runID, nodeID string) lang.Tag {
	if db == nil {
		return lang.Default
	}
	if solo {
		return solomodule.NewRecords(db).SessionLanguage(threadID)
	}
	return runmodule.New(db).SandboxAgentLanguage(runID, nodeID)
}
