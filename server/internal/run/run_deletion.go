package run

import (
	"context"
	"errors"
	"fmt"

	"github.com/cocofhu/grasp/internal/models"
	runapi "github.com/cocofhu/grasp/internal/run/api"
	"github.com/cocofhu/grasp/internal/run/internal/store"
	"gorm.io/gorm"
)

var (
	// ErrRunNotFound is returned when Delete targets a missing run id.
	ErrRunNotFound = errors.New("run not found")
	// ErrRunNotDeletable is returned when the run status is outside
	// the terminal set (queued/running/waiting_human, etc.).
	ErrRunNotDeletable = errors.New("cannot delete run: only completed, failed or cancelled runs can be deleted")
)

// Delete permanently removes a completed/failed/cancelled run and its
// associated rows so the run no longer appears in lists/details or related UI
// entry points. Active (queued/running/waiting_human) runs are rejected with
// ErrRunNotDeletable. Missing runs return ErrRunNotFound. Does not touch
// WorkflowDef, WorkflowVersion, or WorkflowAPIKey.
func (s *Service) Delete(id string) error {
	run, ok := s.Get(id)
	if !ok {
		return ErrRunNotFound
	}
	if err := rejectIfNotDeletable(run.Status); err != nil {
		return err
	}

	if s.removeRun == nil {
		return errors.New("run removal is not configured")
	}
	// Delete starts on the catalog's stored GORM session. The work unit
	// inherits that session's statement context when it opens the transaction.
	return s.removeRun(context.Background(), id)
}

// NewWithRemoval builds the run service with its lifecycle operation.
func NewWithRemoval(db *gorm.DB, removeRun func(context.Context, string) error) *Service {
	return &Service{db: db, removeRun: removeRun}
}

type runDeletion struct{ *store.RunDeletion }

func NewRunDeletion(db *gorm.DB) runapi.RunDeletion {
	return runDeletion{RunDeletion: store.NewRunDeletion(db)}
}

func (d runDeletion) RequireTerminalForDeletion(ctx context.Context, runID string) error {
	// Re-check inside the transaction so a status change or concurrent
	// deletion after the original pre-check is observed.
	status, err := d.StatusForDeletion(ctx, runID)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return ErrRunNotFound
	}
	if err != nil {
		return err
	}
	return rejectIfNotDeletable(status)
}

// rejectIfNotDeletable returns the original deletion status error.
func rejectIfNotDeletable(status models.RunStatus) error {
	if status.IsTerminal() {
		return nil
	}
	switch status {
	case models.RunStatusQueued, models.RunStatusRunning, models.RunStatusWaitingHuman:
		return fmt.Errorf("%w: cancel or wait until the run ends (status %q)", ErrRunNotDeletable, status)
	default:
		// unexpected non-deletable status
		return fmt.Errorf("%w (status %q)", ErrRunNotDeletable, status)
	}
}
