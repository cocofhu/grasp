package services

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/cocofhu/grasp/internal/models"
	sandboxapi "github.com/cocofhu/grasp/internal/sandbox/api"
)

// Reclaim saves one successful recovery point before releasing any runtime
// resource. All purposes/backends share this state transition and retry path.
func (s *SandboxService) Reclaim(ctx context.Context, id uint) error {
	unlock, err := s.lockSoloRecovery(ctx, id)
	if err != nil {
		return err
	}
	defer unlock()
	return s.reclaimLocked(ctx, id, false)
}

func (s *SandboxService) reclaimLocked(ctx context.Context, id uint, automatic bool) error {
	row, err := s.Get(id)
	if err != nil {
		return err
	}
	if row.CleanupPending {
		return fmt.Errorf("sandbox is not available for idle recovery")
	}
	if row.RecoveryPhase == models.SandboxRecoveryPhaseReleasing {
		return s.finishSavedRelease(ctx, row)
	}
	if row.Status == models.SandboxStatusStopped {
		return nil
	}
	if row.Status != models.SandboxStatusRunning {
		return fmt.Errorf("sandbox is not available for idle recovery")
	}
	if s.modelBusy(row) {
		s.MarkModelActivity(id)
		return fmt.Errorf("sandbox has an active task or queued request")
	}
	if automatic && s.keepAlive(row) {
		return errors.New("automatic reclaim is disabled for this sandbox")
	}
	if automatic && s.externalBusy(id) {
		return errors.New("sandbox has an open external connection")
	}
	if automatic && !s.idleDue(row, time.Now()) {
		return errors.New("sandbox has recent model activity")
	}
	return s.reclaimWithGuest(ctx, s.reclaimTarget(id, row), automatic)
}

func (s *SandboxService) reclaimTarget(id uint, row *models.Sandbox) sandboxapi.ReclaimTarget {
	release := s.reclaimRelease(id, row)
	release.RecordStopped = func() error {
		now := time.Now()
		if err := s.db.Model(&models.Sandbox{}).Where("id = ? AND status = ?", id, models.SandboxStatusSaving).Updates(map[string]any{
			"status": models.SandboxStatusStopped, "recovery_kind": row.RecoveryKind, "recovery_phase": "", "error": "", "updated_at": now,
		}).Error; err != nil {
			return err
		}
		row.Status = models.SandboxStatusStopped
		return nil
	}
	return sandboxapi.ReclaimTarget{
		Release:   release,
		IdleSince: s.modelIdleSince(row),
		OpenWorkspace: func(ctx context.Context) (sandboxapi.ReclaimWorkspace, error) {
			sb, err := s.soloHandle(ctx, id)
			if err != nil {
				return sandboxapi.ReclaimWorkspace{}, err
			}
			return sandboxapi.ReclaimWorkspace{
				Activity: sb.RuntimeActivity,
				Save:     func(ctx context.Context) error { return s.saveWorkspace(ctx, row, sb) },
				Archive:  func(ctx context.Context) { s.archiveWorkspaceChanges(ctx, row, sb) },
				Recheck: func(ctx context.Context, idleSince time.Time, automatic bool) error {
					return s.recheckBeforeRelease(ctx, row, sb, idleSince, automatic)
				},
			}, nil
		},
		MarkActivity: func() { s.MarkModelActivity(id) },
		HasBackup:    func() bool { return s.backups != nil },
		BeginSave: func(value string) error {
			kind := models.SandboxRecoveryKind(value)
			res := s.db.Model(&models.Sandbox{}).Where("id = ? AND status = ? AND cleanup_pending = ?", id, models.SandboxStatusRunning, false).
				Updates(map[string]any{"status": models.SandboxStatusSaving, "recovery_kind": kind, "recovery_phase": "archiving", "error": ""})
			if res.Error != nil {
				return res.Error
			}
			if res.RowsAffected != 1 {
				return errors.New("sandbox changed before it could be saved")
			}
			row.RecoveryKind, row.RecoveryPhase = kind, models.SandboxRecoveryPhaseArchiving
			return nil
		},
		MarkReleasing: func() error {
			err := s.db.Model(&models.Sandbox{}).Where("id = ? AND status = ?", id, models.SandboxStatusSaving).Update("recovery_phase", "releasing").Error
			if err == nil {
				row.RecoveryPhase = models.SandboxRecoveryPhaseReleasing
			}
			return err
		},
		NotifySolo: func(automatic bool) {
			if row.Purpose != models.SandboxPurposeSolo {
				return
			}
			// The conversation stays open after an idle reclaim. A manual stop
			// changes the session state explicitly.
			if !automatic {
				s.db.Model(&models.SoloSession{}).Where("sandbox_id = ? AND status IN ?", id,
					[]models.SoloStatus{models.SoloStatusRunning, models.SoloStatusStopping}).Updates(map[string]any{"status": models.SoloStatusStopped, "error": ""})
			}
			s.invokeSoloPausedHook(id)
		},
	}
}

func (s *SandboxService) reclaimRelease(id uint, row *models.Sandbox) sandboxapi.ReclaimRelease {
	return sandboxapi.ReclaimRelease{
		Name:          row.Name,
		RecordFailure: func(ctx context.Context, err error) { s.recordReclaimFailure(ctx, row, err) },
		Teardown:      func() { s.teardownLive(id) },
		Prune:         func(ctx context.Context, keep int) error { return s.pruneRecoveryPoints(ctx, row, keep) },
	}
}

func (s *SandboxService) finishSavedRelease(ctx context.Context, row *models.Sandbox) error {
	release := s.reclaimRelease(row.ID, row)
	release.RecordStopped = func() error {
		return s.db.Model(&models.Sandbox{}).Where("id = ? AND recovery_phase = ?", row.ID, "releasing").Updates(map[string]any{
			"status": models.SandboxStatusStopped, "recovery_phase": "", "error": "",
		}).Error
	}
	return s.finishSavedGuestRelease(ctx, release, func(ctx context.Context) error {
		if row.RecoveryKind == models.SandboxRecoveryKindFiles {
			point, ok := latestRecoveryPoint(row)
			if !ok {
				return errors.New("release recovery point is missing")
			}
			if err := s.verifyRecoveryPoint(ctx, point); err != nil {
				return err
			}
		} else if row.RecoveryKind != models.SandboxRecoveryKindSnapshot {
			return errors.New("release recovery kind is missing")
		}
		return nil
	})
}
