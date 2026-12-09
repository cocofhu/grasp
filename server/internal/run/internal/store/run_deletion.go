package store

import (
	"context"

	"github.com/cocofhu/grasp/internal/database"
	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/run/workspaceowner"
	"gorm.io/gorm"
)

type RunDeletion struct{ db database.Handle }

func NewRunDeletion(db *gorm.DB) *RunDeletion {
	return &RunDeletion{db: database.NewHandle(db)}
}

func (d *RunDeletion) StatusForDeletion(ctx context.Context, runID string) (models.RunStatus, error) {
	var run models.Run
	err := d.db.For(ctx).First(&run, "id = ?", runID).Error
	return run.Status, err
}

func (d *RunDeletion) DeleteStatesAndVariablesForRun(ctx context.Context, runID string) error {
	db := d.db.For(ctx)
	if err := db.Where("run_id = ?", runID).Delete(&models.StateRun{}).Error; err != nil {
		return err
	}
	return db.Where("run_id = ?", runID).Delete(&models.RunVariable{}).Error
}

func (d *RunDeletion) DeleteGatesConversationsAndReferencesForRun(ctx context.Context, runID string) error {
	db := d.db.For(ctx)
	for _, row := range []any{&models.Gate{}, &models.ReactConversation{}, &RunReference{}} {
		if err := db.Where("run_id = ?", runID).Delete(row).Error; err != nil {
			return err
		}
	}
	return nil
}

func (d *RunDeletion) LockWorkspaceOwner(ctx context.Context, runID string) error {
	return workspaceowner.Lock(d.db.For(ctx), runID)
}

func (d *RunDeletion) DeleteRunRow(ctx context.Context, runID string) error {
	return d.db.For(ctx).Delete(&models.Run{}, "id = ?", runID).Error
}
