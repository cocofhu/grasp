package store

import (
	"context"

	"github.com/cocofhu/grasp/internal/database"
	"github.com/cocofhu/grasp/internal/models"
	"gorm.io/gorm"
)

type WorkflowRunDeletion struct {
	db          database.Handle
	sessionOnly bool
}

func NewWorkflowRunDeletion(db *gorm.DB, sessionOnly bool) *WorkflowRunDeletion {
	return &WorkflowRunDeletion{db: database.NewHandle(db), sessionOnly: sessionOnly}
}

// workflowRuns applies the same scope to both the dependent rows and the final delete.
func (d *WorkflowRunDeletion) workflowRuns(ctx context.Context, id string) *gorm.DB {
	q := d.db.For(ctx).Model(&models.Run{}).Where("workflow_id = ?", id)
	if d.sessionOnly {
		q = q.Where("execution_version = ?", models.RunExecutionSession)
	}
	return q
}

func (d *WorkflowRunDeletion) RunIDsForWorkflow(ctx context.Context, workflowID string) ([]string, error) {
	var runIDs []string
	err := d.workflowRuns(ctx, workflowID).Pluck("id", &runIDs).Error
	return runIDs, err
}

func (d *WorkflowRunDeletion) DeleteStatesAndVariables(ctx context.Context, runIDs []string) error {
	db := d.db.For(ctx)
	if err := db.Where("run_id IN ?", runIDs).Delete(&models.StateRun{}).Error; err != nil {
		return err
	}
	return db.Where("run_id IN ?", runIDs).Delete(&models.RunVariable{}).Error
}

func (d *WorkflowRunDeletion) DeleteRunsForWorkflow(ctx context.Context, workflowID string) error {
	return d.workflowRuns(ctx, workflowID).Delete(&models.Run{}).Error
}
