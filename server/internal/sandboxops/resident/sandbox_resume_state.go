package resident

import (
	"context"
	"errors"
	"fmt"
	"io"
	"time"

	conversationrecords "github.com/cocofhu/grasp/internal/conversation/api/storage"
	"github.com/cocofhu/grasp/internal/gateway"
	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/prompts"
	sandboxapi "github.com/cocofhu/grasp/internal/sandbox/api"
	sandboxrecord "github.com/cocofhu/grasp/internal/sandbox/api/record"
	sandboxrecords "github.com/cocofhu/grasp/internal/sandbox/api/storage"
	"github.com/cocofhu/grasp/internal/sandboxops"
)

// EnsureRunning restores the newest successful point before publishing a
// running environment. It never falls back to an older point on corruption.
func (s *Service) EnsureRunning(ctx context.Context, id uint) (*gateway.Sandbox, bool, error) {
	unlock, err := s.lockSandboxRecovery(ctx, id)
	if err != nil {
		return nil, false, err
	}
	defer unlock()
	return s.ensureRunningLocked(ctx, id)
}

func (s *Service) ensureRunningLocked(ctx context.Context, id uint) (*gateway.Sandbox, bool, error) {
	row, err := s.Get(id)
	if err != nil {
		return nil, false, err
	}
	if !row.HasProject() {
		return nil, false, errors.New("sandbox has no project owner")
	}
	if row.StartState != models.SandboxStartNormal {
		return nil, false, errors.New("project allocation not ready")
	}
	if row.CleanupPending || row.Status == models.SandboxStatusDeleting {
		return nil, false, errors.New("sandbox cancellation cleanup is in progress")
	}
	if row.WorkspaceLeases.Releasing(time.Now()) {
		return nil, false, errors.New("sandbox save is in progress")
	}
	if row.RecoveryPhase == models.SandboxRecoveryPhaseReleasing {
		if err := s.finishSavedRelease(ctx, row); err != nil {
			return nil, false, fmt.Errorf("complete saved sandbox release: %w", err)
		}
		row.Status, row.RecoveryPhase = models.SandboxStatusStopped, models.SandboxRecoveryPhaseUnset
	}
	return s.resumeGuest(ctx, s.resumeTarget(id, row), func() (gateway.Spec, error) {
		return s.prepareRecoveryInputs(row)
	})
}

func (s *Service) resumeTarget(id uint, row *sandboxrecord.Resident) sandboxops.ResumeTarget {
	records := sandboxrecords.NewRecords(s.db)
	return sandboxops.ResumeTarget{
		Validate: func(ctx context.Context, sb *gateway.Sandbox) error {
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
		RecoverOriginal: func() error {
			if err := records.ResumeGuestAfterInterruptedSave(id); err != nil {
				return err
			}
			row.Status = models.SandboxStatusRunning
			return nil
		},
		Touch:        func() { s.TouchActivity(id) },
		NotifyPaused: func() { s.invokeConversationPausedHook(row.ID) },
		LatestPoint: func() (sandboxops.ResumePoint, bool) {
			point, ok := row.LatestRecoveryPoint()
			if !ok {
				return sandboxops.ResumePoint{}, false
			}
			return sandboxops.ResumePoint{
				Key: point.Key, Verify: func(ctx context.Context) error { return s.verifyRecoveryPoint(ctx, point) },
				Restore: func(ctx context.Context, extract func(context.Context, io.Reader) error) error {
					if err := s.restoreWorkspace(ctx, extract, point); err != nil {
						return err
					}
					return conversationrecords.NewRecords(s.db).PrepareRestoredSessions(ctx, id)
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
