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
	if row.ProjectID == nil || row.ProjectOwner == "" {
		return nil, false, errors.New("sandbox has no project owner")
	}
	if row.StartState != models.SandboxStartNormal {
		return nil, false, errors.New("project allocation not ready")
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
	return s.resumeGuest(ctx, s.resumeTarget(id, row), func() (sandbox.Spec, error) {
		return s.prepareRecoveryInputs(row)
	})
}

func (s *Service) resumeTarget(id uint, row *sandboxrecord.Resident) sandboxapi.ResumeTarget {
	records := sandboxrecords.NewRecords(s.db)
	return sandboxapi.ResumeTarget{
		Validate: func(ctx context.Context, sb *sandbox.Sandbox) error {
			if row.ProjectID == nil || s.validateWorkspace == nil {
				return nil
			}
			return s.validateWorkspace(ctx, row.ProjectOwner, *row.ProjectID, sb)
		},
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
				Key: point.Key, Verify: func(ctx context.Context) error { return s.verifyRecoveryPoint(ctx, point) },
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
			message := prompts.StoredFailureText(s.Language(row.ID), prompts.NewError(prompts.StatusRestoreIncompleteKept, prompts.Args{"Detail": err}))
			_ = records.RecordResumeFailure(id, failedStatus, message)
		},
		RecordRunning: func(endpoint sandboxapi.ResidentEndpoint) error {
			return records.RecordResumed(id, endpoint, row.GitBindingsFingerprint, time.Now())
		},
	}
}
