package resident

import (
	"context"
	"errors"
	"fmt"
	"io"
	"time"

	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/prompts"
	sandboxrecords "github.com/cocofhu/grasp/internal/sandbox"
	sandboxapi "github.com/cocofhu/grasp/internal/sandbox/api"
	sandboxrecord "github.com/cocofhu/grasp/internal/sandbox/record"
	sandbox "github.com/cocofhu/grasp/internal/sandboxgw"
)

// EnsureRunning restores the newest successful point before publishing a
// running environment. It never falls back to an older point on corruption.
func (s *Service) EnsureRunning(ctx context.Context, id uint) (*sandbox.Sandbox, bool, error) {
	unlock, err := s.lockSoloRecovery(ctx, id)
	if err != nil {
		return nil, false, err
	}
	defer unlock()
	return s.ensureRunningLocked(ctx, id)
}

func (s *Service) ensureRunningLocked(ctx context.Context, id uint) (*sandbox.Sandbox, bool, error) {
	row, err := s.Get(id)
	if err != nil {
		return nil, false, err
	}
	return s.resumeResidentLocked(ctx, row)
}

// Use the same observation that authorized the wake. A second read here
// could turn a concurrent manual stop into an unrelated restore request.
func (s *Service) resumeResidentLocked(ctx context.Context, row *sandboxrecord.Resident) (*sandbox.Sandbox, bool, error) {
	id := row.ID
	attach := row.Status == models.SandboxStatusRunning && row.RecoveryPhase != models.SandboxRecoveryPhaseReleasing
	if row.Purpose == models.SandboxPurposeSolo && !attach {
		owned, release, err := s.claimSoloRestore(ctx, id)
		if err != nil {
			return nil, false, err
		}
		defer release()
		ctx = owned
		row, err = s.Get(id)
		if err != nil {
			return nil, false, err
		}
	}
	if row.CleanupPending || row.Status == models.SandboxStatusDeleting {
		return nil, false, errors.New("sandbox cancellation cleanup is in progress")
	}
	if row.RecoveryPhase == models.SandboxRecoveryPhaseReleasing {
		if err := s.finishSavedRelease(ctx, row); err != nil {
			return nil, false, fmt.Errorf("complete saved sandbox release: %w", err)
		}
		row.Status, row.RecoveryPhase = models.SandboxStatusStopped, models.SandboxRecoveryPhaseUnset
	}
	target := s.resumeTarget(id, row)
	if target.Solo && attach {
		target.ClaimRestore = func(ctx context.Context) (context.Context, func(), error) {
			return s.claimPausedGuest(ctx, row)
		}
	}
	return s.resumeGuest(ctx, target, func() (sandbox.Spec, error) {
		return s.prepareRecoveryInputs(row)
	})
}

// A peer may have stopped or even resumed this guest during the probe.
// Never start the old workspace on behalf of that stale wake request.
func (s *Service) claimPausedGuest(ctx context.Context, row *sandboxrecord.Resident) (context.Context, func(), error) {
	owned, release, err := s.claimSoloRestore(ctx, row.ID)
	if err != nil {
		return nil, nil, err
	}
	fresh, err := s.Get(row.ID)
	if err != nil {
		release()
		return nil, nil, err
	}
	if fresh.CleanupPending || fresh.Status != row.Status || fresh.Name != row.Name || fresh.ThreadID != row.ThreadID ||
		fresh.RecoveryKind != row.RecoveryKind || fresh.RecoveryPhase != row.RecoveryPhase || !fresh.UpdatedAt.Equal(row.UpdatedAt) {
		release()
		return nil, nil, sandbox.ErrPausePending
	}
	return owned, release, nil
}

func (s *Service) resumeTarget(id uint, row *sandboxrecord.Resident) sandboxapi.ResumeTarget {
	records := sandboxrecords.NewRecords(s.db)
	return sandboxapi.ResumeTarget{
		Name: row.Name, Password: row.Token,
		RecordedRunning: row.Status == models.SandboxStatusRunning,
		InterruptedSave: row.Status == models.SandboxStatusSaving,
		SavedFiles:      row.RecoveryKind == models.SandboxRecoveryKindFiles,
		SavedSnapshot:   row.RecoveryKind == models.SandboxRecoveryKindSnapshot,
		DetectRecovery:  row.RecoveryKind == models.SandboxRecoveryKindUnset,
		Solo:            row.Purpose == models.SandboxPurposeSolo,
		RecoverOriginal: func() error {
			if err := records.ResumeGuestAfterInterruptedSave(id); err != nil {
				return err
			}
			row.Status = models.SandboxStatusRunning
			return nil
		},
		Touch:        func() { s.TouchActivity(id) },
		NotifyPaused: func() { s.invokeSoloPausedHook(row.ID) },
		LatestPoint: func() (sandboxapi.ResumePoint, bool) {
			point, ok := row.LatestRecoveryPoint()
			if !ok {
				return sandboxapi.ResumePoint{}, false
			}
			return sandboxapi.ResumePoint{
				Verify: func(ctx context.Context) error { return s.verifyRecoveryPoint(ctx, point) },
				Restore: func(ctx context.Context, extract func(context.Context, io.Reader) error) error {
					return s.restoreWorkspace(ctx, extract, point)
				},
			}, true
		},
		Reserve:  func() (func(bool), error) { return s.reserveSandbox(id) },
		Teardown: func() { s.teardownLive(id) },
		RecordFailure: func(err error, stopped bool) {
			failedStatus := "error"
			if stopped {
				failedStatus = "stopped"
			}
			message := prompts.StoredFailureText(s.rowLanguage(row), prompts.NewError(prompts.StatusRestoreIncompleteKept, prompts.Args{"Detail": err}))
			_ = records.RecordResumeFailure(id, failedStatus, message)
		},
		RecordRunning: func(endpoint sandboxapi.ResidentEndpoint) error {
			return records.RecordResumed(id, endpoint, row.ModelBindingFingerprint, row.GitBindingsFingerprint, time.Now())
		},
	}
}
