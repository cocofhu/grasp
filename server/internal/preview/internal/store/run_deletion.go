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

func (d *RunDeletion) DeletePreviewRecordsForRun(ctx context.Context, runID string) error {
	db := d.db.For(ctx)
	if err := db.Where("run_id = ?", runID).Delete(&models.PreviewIssue{}).Error; err != nil {
		return err
	}
	return db.Where("run_id = ?", runID).Delete(&models.RunPreviewPort{}).Error
}
