package lifecycle

import (
	"context"

	artifactapi "github.com/cocofhu/grasp/internal/artifact/api"
	"github.com/cocofhu/grasp/internal/database"
	runapi "github.com/cocofhu/grasp/internal/run/api"
	workflowapi "github.com/cocofhu/grasp/internal/workflow/api"
	"gorm.io/gorm"
)

type WorkflowRemoval struct {
	cleanup   runCleanup
	db        database.Handle
	runs      runapi.WorkflowRunDeletion
	artifacts artifactapi.WorkflowArtifactDeletion
	workflows workflowapi.DefinitionDeletion
}

func NewWorkflowRemoval(db *gorm.DB, runs runapi.WorkflowRunDeletion, artifacts artifactapi.WorkflowArtifactDeletion, workflows workflowapi.DefinitionDeletion, cleanups ...RunCleanup) *WorkflowRemoval {
	return &WorkflowRemoval{cleanup: newRunCleanup(db, cleanups), db: database.NewHandle(db), runs: runs, artifacts: artifacts, workflows: workflows}
}

// RemoveWorkflow removes the workflow and its run records in their original order.
func (r *WorkflowRemoval) RemoveWorkflow(ctx context.Context, workflowID string) error {
	var pending []uint
	err := r.db.For(ctx).Transaction(func(tx *gorm.DB) error {
		txCtx := database.WithTx(ctx, tx)
		runIDs, err := r.runs.RunIDsForWorkflow(txCtx, workflowID)
		if err != nil {
			return err
		}
		if len(runIDs) > 0 {
			if err := r.runs.DeleteStatesAndVariables(txCtx, runIDs); err != nil {
				return err
			}
			if err := r.artifacts.DeleteWorkflowArtifacts(txCtx, runIDs); err != nil {
				return err
			}
			pending, err = r.cleanup.prepare(txCtx, runIDs)
			if err != nil {
				return err
			}
			if len(pending) > 0 {
				if err := r.cleanup.boxes.DeleteRunSandboxLogs(txCtx, runIDs); err != nil {
					return err
				}
			}
			if err := r.runs.DeleteRunsForWorkflow(txCtx, workflowID); err != nil {
				return err
			}
		}
		return r.workflows.DeleteVersionsAndHead(txCtx, workflowID)
	})
	if err == nil {
		r.cleanup.release(ctx, pending)
	}
	return err
}
