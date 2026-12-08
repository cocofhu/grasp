package services

import (
	"context"
	"errors"
	"io"
	"time"

	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/prompts"
	sandboxrecords "github.com/cocofhu/grasp/internal/sandbox"
	sandbox "github.com/cocofhu/grasp/internal/sandboxgw"
	"github.com/cocofhu/grasp/internal/solobackup"
	"gorm.io/gorm"
)

func (s *SandboxService) SetBackupStore(store solobackup.Store) { s.backups = store }
func (s *SandboxService) SetBackupKeep(keep int) {
	if keep < 1 {
		keep = 1
	}
	s.backupKeep.Store(int64(keep))
}
func (s *SandboxService) keepRecoveryPoints() int {
	if keep := int(s.backupKeep.Load()); keep > 0 {
		return keep
	}
	return 1
}

func (s *SandboxService) saveWorkspace(ctx context.Context, row *models.Sandbox, sb *sandbox.Sandbox) error {
	return s.archives.Save(ctx, row.ID, &row.RecoveryPoints, sb.ArchiveWorkspace, s.writeRecoveryPoints(row.ID))
}

func (s *SandboxService) verifyRecoveryPoint(ctx context.Context, point models.SandboxRecoveryPoint) error {
	return s.archives.Verify(ctx, point)
}

func (s *SandboxService) persistRecoveryPoints(row *models.Sandbox) error {
	return sandboxrecords.NewRecords(s.db).SaveRecoveryPoints(row.ID, row.RecoveryPoints)
}

func (s *SandboxService) writeRecoveryPoints(id uint) func([]models.SandboxRecoveryPoint) error {
	return func(points []models.SandboxRecoveryPoint) error {
		return sandboxrecords.NewRecords(s.db).SaveRecoveryPoints(id, points)
	}
}

func (s *SandboxService) pruneRecoveryPoints(ctx context.Context, row *models.Sandbox, keep int) error {
	return s.archives.Prune(ctx, &row.RecoveryPoints, keep, s.writeRecoveryPoints(row.ID))
}

func latestRecoveryPoint(row *models.Sandbox) (models.SandboxRecoveryPoint, bool) {
	for _, p := range row.RecoveryPoints {
		if !p.Deleting {
			return p, true
		}
	}
	return models.SandboxRecoveryPoint{}, false
}

func (s *SandboxService) recordReclaimFailure(ctx context.Context, row *models.Sandbox, cause error) {
	if errors.Is(cause, sandbox.ErrPausePending) {
		return // The existing release intent will confirm the same pause.
	}
	status, probeErr := s.mgr.ProbeStatus(ctx, row.Name)
	next := "saving"
	if probeErr == nil && status == string(models.SandboxObservationRunning) && row.RecoveryPhase != models.SandboxRecoveryPhaseReleasing {
		next = "running"
	}
	if probeErr == nil && row.RecoveryPhase == models.SandboxRecoveryPhaseReleasing && workloadReleasedStatus(status) {
		next = "stopped"
		s.teardownLive(row.ID)
	}
	// Preserve the incomplete operation even if the provider confirms compute
	// has stopped. Releasing quota is not a claim that its backup cleanup or
	// physical storage reclamation has completed; wake must finish this intent.
	message := failureText(s.rowLanguage(row), prompts.NewError(prompts.StatusReclaimIncomplete, prompts.Args{"Detail": cause}))
	_ = sandboxrecords.NewRecords(s.db).RecordReclaimFailure(row.ID, row.RecoveryPhase, next, message)
}

func (s *SandboxService) restoreWorkspace(ctx context.Context, extract func(context.Context, io.Reader) error, point models.SandboxRecoveryPoint) error {
	return s.archives.Restore(ctx, extract, point)
}

func (s *SandboxService) idleDue(row *models.Sandbox, now time.Time) bool {
	return !s.reclaimIdleSince(row).Add(s.IdleTTL()).After(now)
}

// modelBusy reports control-plane turns and queued requests.
func (s *SandboxService) modelBusy(row *models.Sandbox) bool {
	return s.isBusyRow(row) || s.soloBusy != nil && s.soloBusy(row.ID)
}

func (s *SandboxService) recheckBeforeRelease(ctx context.Context, row *models.Sandbox, sb *sandbox.Sandbox, idleSince time.Time, automatic bool) error {
	fresh, err := s.Get(row.ID)
	if err != nil {
		return err
	}
	if s.modelBusy(fresh) || s.modelIdleSince(fresh).After(idleSince) {
		return errors.New("a model turn started while saving")
	}
	if automatic && s.keepAlive(fresh) {
		return errors.New("automatic reclaim was disabled while saving")
	}
	if automatic && s.externalBusy(fresh.ID) {
		return errors.New("an external connection opened while saving")
	}
	busy, err := sb.RuntimeActivity(ctx)
	if err == nil && busy {
		s.MarkModelActivity(row.ID)
		err = errors.New("a model turn started while saving")
	}
	return err
}

// RetryRecoveryCleanup handles only cleanup already authorized by cancellation
// or successful retention pruning; it never creates periodic backups.
func (s *SandboxService) RetryRecoveryCleanup(ctx context.Context) {
	rows, err := sandboxrecords.NewRecords(s.db).RecoveryCandidates()
	if err != nil {
		return
	}
	cancelledRuns := make(map[string]bool)
	for _, row := range rows {
		if ctx.Err() != nil {
			return
		}
		if row.Purpose == models.SandboxPurposeRun && !row.CleanupPending {
			if cancelledRuns[row.RunID] {
				continue
			}
			var run models.Run
			if s.db.Select("status").First(&run, "id = ?", row.RunID).Error == nil && run.Status == models.RunStatusCancelled {
				_ = s.CancelRunSandboxes(ctx, row.RunID)
				cancelledRuns[row.RunID] = true
				continue
			}
		}
		if row.CleanupPending {
			_ = s.Destroy(ctx, row.ID)
			continue
		}
		if row.Purpose == models.SandboxPurposeSolo && row.Status == models.SandboxStatusStopped && row.RecoveryPhase == models.SandboxRecoveryPhaseUnset {
			// A crash or failed archive prune can happen after the completed
			// recovery operation but before the manual-stop session update.
			res := s.db.Model(&models.SoloSession{}).Where("sandbox_id = ? AND status = ?", row.ID, models.SoloStatusStopping).
				Updates(map[string]any{"status": models.SoloStatusStopped, "error": ""})
			if res.Error == nil && res.RowsAffected > 0 {
				s.invokeSoloPausedHook(row.ID)
			}
		}
		if row.Purpose == models.SandboxPurposeSolo && row.Status == models.SandboxStatusRunning {
			var session models.SoloSession
			if s.db.Where("sandbox_id = ? AND status = ?", row.ID, models.SoloStatusStopping).First(&session).Error == nil {
				_ = s.Reclaim(ctx, row.ID)
				continue
			}
		}
		if row.Status == models.SandboxStatusSaving || row.Status == models.SandboxStatusResuming || row.RecoveryPhase == models.SandboxRecoveryPhaseReleasing {
			s.reconcileRecoveryState(ctx, &row)
			continue
		}
		if len(row.RecoveryPoints) == 0 {
			continue
		}
		unlock, err := s.lockSoloRecovery(ctx, row.ID)
		if err != nil {
			return
		}
		if fresh, err := s.Get(row.ID); err == nil {
			_ = s.pruneRecoveryPoints(ctx, fresh, s.keepRecoveryPoints())
		}
		unlock()
	}
}

// CancelSandbox records deletion intent before attempting external cleanup.
// Its retained row is the durable retry queue if the gateway/store is down.
func (s *SandboxService) CancelSandbox(ctx context.Context, id uint) error {
	if id == 0 {
		return nil
	}
	pending, err := sandboxrecords.NewRecords(s.db).MarkCleanupPending(id)
	if err != nil {
		return err
	}
	if !pending {
		return nil
	}
	s.Cancel(id)
	err = s.Destroy(ctx, id)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil
	}
	return err
}

// reconcileRecoveryState handles a process exit between the gateway operation
// and its local commit. It only observes; it never replays a destructive save.
func (s *SandboxService) reconcileRecoveryState(ctx context.Context, row *models.Sandbox) {
	unlock, err := s.lockSoloRecovery(ctx, row.ID)
	if err != nil {
		return
	}
	defer unlock()
	fresh, err := s.Get(row.ID)
	if err != nil || fresh.Status != row.Status {
		return
	}
	if fresh.RecoveryPhase == models.SandboxRecoveryPhaseReleasing {
		if err := s.finishSavedRelease(ctx, fresh); err != nil {
			return
		}
		if fresh.Purpose == models.SandboxPurposeSolo {
			s.db.Model(&models.SoloSession{}).Where("sandbox_id = ? AND status = ?", row.ID, models.SoloStatusStopping).
				Updates(map[string]any{"status": models.SoloStatusStopped, "error": ""})
			s.invokeSoloPausedHook(row.ID)
		}
		return
	}
	observed, err := s.mgr.ProbeStatus(ctx, row.Name)
	if err != nil {
		return
	}
	kind, err := s.mgr.RecoveryKind(ctx, row.Name)
	if err != nil {
		return
	}
	status := "error"
	if observed == string(models.SandboxObservationStopped) || observed == string(models.SandboxObservationExited) {
		if fresh.Status == models.SandboxStatusSaving && fresh.RecoveryKind == models.SandboxRecoveryKindFiles {
			return // no durable release intent: an older archive cannot authorize deletion
		}
		if kind == models.SandboxRecoveryKindFiles {
			if _, ok := latestRecoveryPoint(fresh); !ok {
				return
			}
			if err := s.mgr.Stop(ctx, row.Name, s.keepRecoveryPoints()); err != nil {
				return
			}
		}
		// Standard E2B can pause independently of Grasp. Observe that state
		// without manufacturing a new recovery point; Start owns readiness.
		status = "stopped"
	}
	if row.Status == models.SandboxStatusSaving && observed == string(models.SandboxObservationRunning) {
		status = "running"
	}
	if row.Status == models.SandboxStatusSaving && status == string(models.SandboxObservationError) {
		return // uncertain archive state stays retryable and continues to occupy capacity
	}
	if row.Status == models.SandboxStatusResuming && kind == models.SandboxRecoveryKindSnapshot && observed == string(models.SandboxObservationRunning) {
		status = "running"
	}
	message := prompts.Text(s.rowLanguage(row), prompts.StatusRestartReconciled, nil)
	if err := sandboxrecords.NewRecords(s.db).ReconcileRecovery(row.ID, row.Status, kind, status, message); err != nil {
		return
	}
	if row.Purpose == models.SandboxPurposeSolo {
		sessionStatus := models.SoloStatusStopped
		if status == string(models.SandboxObservationRunning) {
			sessionStatus = models.SoloStatusRunning
		}
		s.db.Model(&models.SoloSession{}).Where("sandbox_id = ? AND status IN ?", row.ID, []models.SoloStatus{models.SoloStatusStarting, models.SoloStatusStopping}).Update("status", sessionStatus)
		s.invokeSoloPausedHook(row.ID)
	}
}
