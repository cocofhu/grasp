package services

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/cocofhu/grasp/internal/models"
)

const sandboxSaveTimeout = 60 * time.Minute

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
	idleSince := s.modelIdleSince(row)
	sb, err := s.soloHandle(ctx, id)
	if err != nil {
		return err
	}
	// Turns can also start inside the guest (shared or reattached sessions).
	// A failed probe keeps the original guest intact.
	busy, err := sb.RuntimeActivity(ctx)
	if err != nil {
		return fmt.Errorf("check guest activity: %w", err)
	}
	if busy {
		s.MarkModelActivity(id)
		return errors.New("sandbox still has a running model turn")
	}
	kind, err := s.mgr.RecoveryKind(ctx, row.Name)
	if err != nil {
		return err
	}
	if automatic && kind != models.SandboxRecoveryKindSnapshot {
		return errors.New("automatic reclaim only releases snapshot environments")
	}
	if kind == models.SandboxRecoveryKindFiles && s.backups == nil {
		return errors.New("workspace backup storage is unavailable")
	}
	res := s.db.Model(&models.Sandbox{}).Where("id = ? AND status = ? AND cleanup_pending = ?", id, models.SandboxStatusRunning, false).
		Updates(map[string]any{"status": models.SandboxStatusSaving, "recovery_kind": kind, "recovery_phase": "archiving", "error": ""})
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected != 1 {
		return errors.New("sandbox changed before it could be saved")
	}
	row.RecoveryKind, row.RecoveryPhase = kind, models.SandboxRecoveryPhaseArchiving
	ctx, cancel := context.WithTimeout(ctx, sandboxSaveTimeout)
	defer cancel()
	if kind == models.SandboxRecoveryKindFiles {
		err = s.saveWorkspace(ctx, row, sb)
	}
	if err == nil {
		s.archiveWorkspaceChanges(ctx, row, sb)
		// Archiving can take minutes. A turn or keep-alive choice made during
		// the save wins over releasing the workload.
		err = s.recheckBeforeRelease(ctx, row, sb, idleSince, automatic)
	}
	if err == nil {
		// A successful archive from an older attempt is not permission to stop
		// today's guest. Record this attempt's verified release boundary first.
		err = s.db.Model(&models.Sandbox{}).Where("id = ? AND status = ?", id, models.SandboxStatusSaving).Update("recovery_phase", "releasing").Error
		if err == nil {
			row.RecoveryPhase = models.SandboxRecoveryPhaseReleasing
		}
	}
	if err == nil {
		// Stop commits the gateway's backend-specific recovery operation. E2B
		// uses its provider API contract, not a physical storage-reclaim receipt.
		// The gateway retains the specification and provider restore-point IDs.
		err = s.mgr.Stop(ctx, row.Name, s.keepRecoveryPoints())
	}
	if err != nil {
		s.recordReclaimFailure(ctx, row, err)
		return err
	}
	s.teardownLive(id)
	now := time.Now()
	if err = s.db.Model(&models.Sandbox{}).Where("id = ? AND status = ?", id, models.SandboxStatusSaving).Updates(map[string]any{
		"status": models.SandboxStatusStopped, "recovery_kind": kind, "recovery_phase": "", "error": "", "updated_at": now,
	}).Error; err != nil {
		return err
	}
	row.Status, row.RecoveryKind = models.SandboxStatusStopped, kind
	if row.Purpose == models.SandboxPurposeSolo {
		// Idle reclamation keeps the conversation open: its next message wakes
		// the saved environment. A manual stop changes the session explicitly.
		if !automatic {
			s.db.Model(&models.SoloSession{}).Where("sandbox_id = ? AND status IN ?", id,
				[]models.SoloStatus{models.SoloStatusRunning, models.SoloStatusStopping}).Updates(map[string]any{"status": models.SoloStatusStopped, "error": ""})
		}
		s.invokeSoloPausedHook(id)
	}
	return s.pruneRecoveryPoints(ctx, row, s.keepRecoveryPoints())
}

// finishSavedRelease retries only a durable release intent. In particular a
// gateway reporting pending may be halfway through deleting a Deployment/PVC;
// it must finish that same Stop before either freeing quota or starting again.
func (s *SandboxService) finishSavedRelease(ctx context.Context, row *models.Sandbox) error {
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
	if err := s.mgr.Stop(ctx, row.Name, s.keepRecoveryPoints()); err != nil {
		s.recordReclaimFailure(ctx, row, err)
		return err
	}
	if err := s.db.Model(&models.Sandbox{}).Where("id = ? AND recovery_phase = ?", row.ID, "releasing").Updates(map[string]any{"status": models.SandboxStatusStopped, "recovery_phase": "", "error": ""}).Error; err != nil {
		return err
	}
	s.teardownLive(row.ID)
	return s.pruneRecoveryPoints(ctx, row, s.keepRecoveryPoints())
}
