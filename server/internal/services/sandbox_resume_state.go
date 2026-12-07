package services

import (
	"context"
	"errors"
	"fmt"
	"io"
	"time"

	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/prompts"
	sandboxapi "github.com/cocofhu/grasp/internal/sandbox/api"
	sandbox "github.com/cocofhu/grasp/internal/sandboxgw"
)

// EnsureRunning restores the newest successful point before publishing a
// running environment. It never falls back to an older point on corruption.
func (s *SandboxService) EnsureRunning(ctx context.Context, id uint) (*sandbox.Sandbox, bool, error) {
	unlock, err := s.lockSoloRecovery(ctx, id)
	if err != nil {
		return nil, false, err
	}
	defer unlock()
	return s.ensureRunningLocked(ctx, id)
}

func (s *SandboxService) ensureRunningLocked(ctx context.Context, id uint) (*sandbox.Sandbox, bool, error) {
	row, err := s.Get(id)
	if err != nil {
		return nil, false, err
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

func (s *SandboxService) resumeTarget(id uint, row *models.Sandbox) sandboxapi.ResumeTarget {
	return sandboxapi.ResumeTarget{
		Name: row.Name, Password: row.Token,
		RecordedRunning: row.Status == models.SandboxStatusRunning,
		InterruptedSave: row.Status == models.SandboxStatusSaving,
		SavedFiles:      row.RecoveryKind == models.SandboxRecoveryKindFiles,
		SavedSnapshot:   row.RecoveryKind == models.SandboxRecoveryKindSnapshot,
		DetectRecovery:  row.RecoveryKind == models.SandboxRecoveryKindUnset,
		Solo:            row.Purpose == models.SandboxPurposeSolo,
		RecoverOriginal: func() error {
			if err := s.db.Model(&models.Sandbox{}).Where("id = ? AND status = ?", id, models.SandboxStatusSaving).Updates(map[string]any{
				"status": models.SandboxStatusRunning, "error": "",
			}).Error; err != nil {
				return err
			}
			row.Status = models.SandboxStatusRunning
			return nil
		},
		Touch:        func() { s.TouchActivity(id) },
		NotifyPaused: func() { s.invokeSoloPausedHook(row.ID) },
		LatestPoint: func() (sandboxapi.ResumePoint, bool) {
			point, ok := latestRecoveryPoint(row)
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
			_ = s.db.Model(&models.Sandbox{}).Where("id = ?", id).Updates(map[string]any{
				"status": failedStatus, "error": failureText(s.rowLanguage(row), prompts.NewError(prompts.StatusRestoreIncompleteKept, prompts.Args{"Detail": err})),
			}).Error
		},
		RecordRunning: func(endpoint sandboxapi.ResidentEndpoint) error {
			now := time.Now()
			return s.db.Model(&models.Sandbox{}).Where("id = ?", id).Updates(map[string]any{
				"status": models.SandboxStatusRunning, "error": "", "last_active_at": now, "model_active_at": now,
				"host": endpoint.Host, "acp_port": endpoint.ACPPort, "code_server_port": endpoint.CodeServerPort,
				"model_binding_fingerprint": row.ModelBindingFingerprint, "git_bindings_fingerprint": row.GitBindingsFingerprint,
			}).Error
		},
	}
}
