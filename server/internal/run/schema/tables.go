// Package schema supplies the Run tables at their original registration positions.
package schema

import (
	"gorm.io/gorm"

	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/run/internal/store"
)

func References() []any { return []any{&store.RunReference{}} }

// RetireLegacyExecution cancels unfinished legacy runs without rewriting their
// visits, artifacts or completed results. AutoMigrate supplies version zero for
// databases created before the per-run execution version was introduced.
func RetireLegacyExecution(db *gorm.DB) error {
	terminal := []models.RunStatus{models.RunStatusCompleted, models.RunStatusFailed, models.RunStatusCancelled}
	return db.Model(&models.Run{}).
		Where("execution_version = ? AND (status IS NULL OR status NOT IN ?)", models.RunExecutionLegacy, terminal).
		UpdateColumn("status", models.RunStatusCancelled).Error
}
