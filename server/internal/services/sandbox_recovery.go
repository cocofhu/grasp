package services

import (
	"context"
	"errors"
	sandboxapi "github.com/cocofhu/grasp/internal/sandbox/api"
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

func (s *SandboxService) saveWorkspace(ctx context.Context, row *sandboxapi.Resident, sb *sandbox.Sandbox) error {
	return s.archives.Save(ctx, row.ID, &row.RecoveryPoints, sb.ArchiveWorkspace, s.writeRecoveryPoints(row.ID))
}

func (s *SandboxService) verifyRecoveryPoint(ctx context.Context, point models.SandboxRecoveryPoint) error {
	return s.archives.Verify(ctx, point)
}

func (s *SandboxService) persistRecoveryPoints(row *sandboxapi.Resident) error {
	return sandboxrecords.NewRecords(s.db).SaveRecoveryPoints(row.ID, row.RecoveryPoints)
}

func (s *SandboxService) writeRecoveryPoints(id uint) func([]models.SandboxRecoveryPoint) error {
	return func(points []models.SandboxRecoveryPoint) error {
		return sandboxrecords.NewRecords(s.db).SaveRecoveryPoints(id, points)
	}
}

func (s *SandboxService) pruneRecoveryPoints(ctx context.Context, row *sandboxapi.Resident, keep int) error {
	return s.archives.Prune(ctx, &row.RecoveryPoints, keep, s.writeRecoveryPoints(row.ID))
}

func latestRecoveryPoint(row *sandboxapi.Resident) (models.SandboxRecoveryPoint, bool) {
	for _, p := range row.RecoveryPoints {
		if !p.Deleting {
			return p, true
		}
	}
	return models.SandboxRecoveryPoint{}, false
}

func (s *SandboxService) recordReclaimFailure(ctx context.Context, row *sandboxapi.Resident, cause error) {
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
	message := prompts.StoredFailureText(s.rowLanguage(row), prompts.NewError(prompts.StatusReclaimIncomplete, prompts.Args{"Detail": cause}))
	_ = sandboxrecords.NewRecords(s.db).RecordReclaimFailure(row.ID, row.RecoveryPhase, next, message)
}

func (s *SandboxService) restoreWorkspace(ctx context.Context, extract func(context.Context, io.Reader) error, point models.SandboxRecoveryPoint) error {
	return s.archives.Restore(ctx, extract, point)
}

func (s *SandboxService) idleDue(row *sandboxapi.Resident, now time.Time) bool {
	return !s.reclaimIdleSince(row).Add(s.IdleTTL()).After(now)
}

// modelBusy reports control-plane turns and queued requests.
func (s *SandboxService) modelBusy(row *sandboxapi.Resident) bool {
	return s.isBusyRow(row) || s.soloBusy != nil && s.soloBusy(row.ID)
}

func (s *SandboxService) recheckBeforeRelease(ctx context.Context, row *sandboxapi.Resident, sb *sandbox.Sandbox, idleSince time.Time, automatic bool) error {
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
	s.sweepRecovery(ctx)
}

func (s *SandboxService) pruneRecoveredResident(ctx context.Context, id uint) {
	if fresh, err := s.Get(id); err == nil {
		_ = s.pruneRecoveryPoints(ctx, fresh, s.keepRecoveryPoints())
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
