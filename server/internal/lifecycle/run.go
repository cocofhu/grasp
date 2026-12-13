package lifecycle

import (
	"context"

	"github.com/cocofhu/grasp/internal/artifact"
	artifactapi "github.com/cocofhu/grasp/internal/artifact/api"
	"github.com/cocofhu/grasp/internal/database"
	"github.com/cocofhu/grasp/internal/preview"
	previewapi "github.com/cocofhu/grasp/internal/preview/api"
	"github.com/cocofhu/grasp/internal/run"
	runapi "github.com/cocofhu/grasp/internal/run/api"
	"github.com/cocofhu/grasp/internal/workspacechanges"
	changesapi "github.com/cocofhu/grasp/internal/workspacechanges/api"
	"gorm.io/gorm"
)

type RunRemoval struct {
	cleanup   runCleanup
	db        database.Handle
	runs      runapi.RunDeletion
	artifacts artifactapi.RunDeletion
	previews  previewapi.RunDeletion
	changes   changesapi.OwnerDeleter
}

// NewRunService wires Run deletion through the participating table owners.
func NewRunService(db *gorm.DB, cleanups ...RunCleanup) *run.Service {
	runs := run.NewRunDeletion(db)
	removal := RunRemoval{cleanup: newRunCleanup(db, cleanups),
		db:        database.NewHandle(db),
		runs:      runs,
		artifacts: artifact.NewRunDeletion(db),
		previews:  preview.NewRunDeletion(db),
		changes:   workspacechanges.NewOwnerDeletion(db, runs.LockWorkspaceOwner),
	}
	return run.NewWithRemoval(db, removal.RemoveRun)
}

// RemoveRun deletes a terminal Run and its related rows in their original order.
func (r RunRemoval) RemoveRun(ctx context.Context, runID string) error {
	var pending []uint
	err := r.db.For(ctx).Transaction(func(tx *gorm.DB) error {
		txCtx := database.WithTx(tx.Statement.Context, tx)
		if err := r.runs.RequireTerminalForDeletion(txCtx, runID); err != nil {
			return err
		}
		if err := r.runs.DeleteStatesAndVariablesForRun(txCtx, runID); err != nil {
			return err
		}
		if err := r.artifacts.DeleteCurrentArtifactsForRun(txCtx, runID); err != nil {
			return err
		}
		if err := r.runs.DeleteReferencesForRun(txCtx, runID); err != nil {
			return err
		}
		if err := r.previews.DeletePreviewRecordsForRun(txCtx, runID); err != nil {
			return err
		}
		var err error
		pending, err = r.cleanup.prepare(txCtx, []string{runID})
		if err != nil {
			return err
		}
		if err := r.cleanup.boxes.DeleteRunSandboxRecords(txCtx, runID, pending); err != nil {
			return err
		}
		if err := r.changes.DeleteOwner(txCtx, changesapi.RunOwner, runID); err != nil {
			return err
		}
		return r.runs.DeleteRunRow(txCtx, runID)
	})
	if err == nil {
		r.cleanup.release(ctx, pending)
	}
	return err
}
