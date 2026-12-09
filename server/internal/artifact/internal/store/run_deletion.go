package store

import (
	"context"

	"github.com/cocofhu/grasp/internal/database"
	"github.com/cocofhu/grasp/internal/models"
	"gorm.io/gorm"
)

type RunDeletion struct{ db database.Handle }

func NewRunDeletion(db *gorm.DB) *RunDeletion {
	return &RunDeletion{db: database.NewHandle(db)}
}

func (d *RunDeletion) DeleteCurrentArtifactsForRun(ctx context.Context, runID string) error {
	return d.db.For(ctx).Where("run_id = ?", runID).Delete(&models.Artifact{}).Error
}
