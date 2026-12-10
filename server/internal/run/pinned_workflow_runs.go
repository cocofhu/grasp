package run

import (
	"github.com/cocofhu/grasp/internal/models"
	runapi "github.com/cocofhu/grasp/internal/run/api"
	"github.com/cocofhu/grasp/internal/run/internal/store"
	"gorm.io/gorm"
)

func ReadPinnedSoloWorkflowRuns(tx *gorm.DB, sessionID, userID string, out *[]runapi.PinnedWorkflowRun) error {
	// A workflow turn can pin an explicit @ reference to this Solo session.
	runs := tx.Model(&store.RunReference{}).Select("run_id").
		Where("kind = ? AND target = ? AND user_id = ?", models.ReferenceKindSolo, sessionID, userID)
	const workflowName = "COALESCE(NULLIF(runs.workflow_name, ''), workflow_defs.name, '')"
	return tx.Model(&models.Run{}).Select("runs.id, "+workflowName+" AS workflow_name").
		Joins("LEFT JOIN workflow_defs ON workflow_defs.id = runs.workflow_id").
		Where("runs.workflow_id <> '' AND runs.id IN (?)", runs).
		Where(workflowName + " <> ''").
		Order("runs.started_at DESC, runs.id DESC").
		Find(out).Error
}
