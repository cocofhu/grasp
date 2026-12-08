package run

import (
	"errors"
	"fmt"

	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/run/internal/store"
	"github.com/cocofhu/grasp/internal/run/workspaceowner"
	"github.com/cocofhu/grasp/internal/workspacechanges"
	changesapi "github.com/cocofhu/grasp/internal/workspacechanges/api"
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

	return s.db.Transaction(func(tx *gorm.DB) error {
		// Re-check inside the transaction so a status change between the
		// pre-check and delete is rejected atomically; a concurrent delete
		// surfaces as not-found.
		var current models.Run
		if err := tx.First(&current, "id = ?", id).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return ErrRunNotFound
			}
			return err
		}
		if err := rejectIfNotDeletable(current.Status); err != nil {
			return err
		}

		for _, m := range []any{
			&models.StateRun{},
			&models.RunVariable{},
			&models.Artifact{},
			&models.Gate{},
			&models.ReactConversation{},
			&store.RunReference{},
			&models.PreviewIssue{},
			&models.RunPreviewPort{},
			&models.SandboxLog{},
			&models.Sandbox{},
		} {
			if err := tx.Where("run_id = ?", id).Delete(m).Error; err != nil {
				return err
			}
		}
		if err := workspacechanges.Deletion(tx, workspaceowner.Lock).DeleteOwner(tx.Statement.Context, changesapi.RunOwner, id); err != nil {
			return err
		}
		return tx.Delete(&models.Run{}, "id = ?", id).Error
	})
}

// DeleteRun permits only the terminal statuses (completed, failed, cancelled).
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
