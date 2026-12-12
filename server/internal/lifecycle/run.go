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
	"github.com/cocofhu/grasp/internal/sandbox"
	sandboxapi "github.com/cocofhu/grasp/internal/sandbox/api"
	"github.com/cocofhu/grasp/internal/workspacechanges"
	changesapi "github.com/cocofhu/grasp/internal/workspacechanges/api"
	"gorm.io/gorm"
)

// RunCleanup removes related data owned by a service bound at the entry point.
// All participants use the same transaction and the same frozen set of run IDs.
type RunCleanup func(context.Context, []string) error

func cleanupRuns(ctx context.Context, ids []string, cleanups []RunCleanup) error {
	for _, cleanup := range cleanups {
		if err := cleanup(ctx, ids); err != nil {
			return err
		}
	}
	return nil
}

type RunRemoval struct {
	cleanups  []RunCleanup
	db        database.Handle
	runs      runapi.RunDeletion
	artifacts artifactapi.RunDeletion
	previews  previewapi.RunDeletion
	sandboxes sandboxapi.RunDeletion
	changes   changesapi.OwnerDeleter
}

// NewRunService wires Run deletion through the participating table owners.
func NewRunService(db *gorm.DB, cleanups ...RunCleanup) *run.Service {
	runs := run.NewRunDeletion(db)
	removal := RunRemoval{cleanups: cleanups,
		db:        database.NewHandle(db),
		runs:      runs,
		artifacts: artifact.NewRunDeletion(db),
		previews:  preview.NewRunDeletion(db),
		sandboxes: sandbox.NewRunDeletion(db),
		changes:   workspacechanges.NewOwnerDeletion(db, runs.LockWorkspaceOwner),
	}
	return run.NewWithRemoval(db, removal.RemoveRun)
}

// RemoveRun deletes a terminal Run and its related rows in their original order.
func (r RunRemoval) RemoveRun(ctx context.Context, runID string) error {
	return r.db.For(ctx).Transaction(func(tx *gorm.DB) error {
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
		if err := r.sandboxes.DeleteRunSandboxRecords(txCtx, runID); err != nil {
			return err
		}
		if err := r.changes.DeleteOwner(txCtx, changesapi.RunOwner, runID); err != nil {
			return err
		}
		if err := cleanupRuns(txCtx, []string{runID}, r.cleanups); err != nil {
			return err
		}
		return r.runs.DeleteRunRow(txCtx, runID)
	})
}
