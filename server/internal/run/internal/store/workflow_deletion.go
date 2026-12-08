package store

import (
	"context"

	"github.com/cocofhu/grasp/internal/database"
	"github.com/cocofhu/grasp/internal/models"
	"gorm.io/gorm"
)

type WorkflowRunDeletion struct{ db database.Handle }

func NewWorkflowRunDeletion(db *gorm.DB) *WorkflowRunDeletion {
	return &WorkflowRunDeletion{db: database.NewHandle(db)}
}

func (d *WorkflowRunDeletion) RunIDsForWorkflow(ctx context.Context, workflowID string) ([]string, error) {
	var runIDs []string
	err := d.db.For(ctx).Model(&models.Run{}).Where("workflow_id = ?", workflowID).Pluck("id", &runIDs).Error
	return runIDs, err
}

func (d *WorkflowRunDeletion) DeleteStatesAndVariables(ctx context.Context, runIDs []string) error {
	db := d.db.For(ctx)
	if err := db.Where("run_id IN ?", runIDs).Delete(&models.StateRun{}).Error; err != nil {
		return err
	}
	return db.Where("run_id IN ?", runIDs).Delete(&models.RunVariable{}).Error
}

func (d *WorkflowRunDeletion) DeleteGatesAndConversations(ctx context.Context, runIDs []string) error {
	db := d.db.For(ctx)
	if err := db.Where("run_id IN ?", runIDs).Delete(&models.Gate{}).Error; err != nil {
		return err
	}
	return db.Where("run_id IN ?", runIDs).Delete(&models.ReactConversation{}).Error
}

func (d *WorkflowRunDeletion) DeleteRunsForWorkflow(ctx context.Context, workflowID string) error {
	return d.db.For(ctx).Where("workflow_id = ?", workflowID).Delete(&models.Run{}).Error
}
