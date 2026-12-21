package resident

import (
	"context"
	"errors"
	"io"
	"slices"
	"time"

	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/prompts"
	sandboxrecords "github.com/cocofhu/grasp/internal/sandbox"
	sandboxrecord "github.com/cocofhu/grasp/internal/sandbox/record"
	sandbox "github.com/cocofhu/grasp/internal/sandboxgw"
	"github.com/cocofhu/grasp/internal/sandboxops"
	"github.com/cocofhu/grasp/internal/solobackup"
	"gorm.io/gorm"
)

func (s *Service) SetBackupStore(store solobackup.Store) { s.backups = store }
func (s *Service) SetBackupKeep(keep int) {
	if keep < 1 {
		keep = 1
	}
	s.backupKeep.Store(int64(keep))
}
func (s *Service) keepRecoveryPoints() int {
	if keep := int(s.backupKeep.Load()); keep > 0 {
		return keep
	}
	return 1
}

func (s *Service) saveWorkspace(ctx context.Context, row *sandboxrecord.Resident, sb *sandbox.Sandbox) error {
	return s.archives.Save(ctx, row.ID, &row.RecoveryPoints, sb.ArchiveWorkspace, s.writeRecoveryPoints(ctx, row))
}

func (s *Service) verifyRecoveryPoint(ctx context.Context, point models.SandboxRecoveryPoint) error {
	return s.archives.Verify(ctx, point)
}

var errRecoveryPointsChanged = errors.New("sandbox recovery points changed")

func (s *Service) writeRecoveryPoints(ctx context.Context, row *sandboxrecord.Resident) func([]models.SandboxRecoveryPoint) error {
	// Save and Prune mutate their input in place between commits.
	previous := slices.Clone(row.RecoveryPoints)
	records := sandboxrecords.NewRecords(s.db)
	return func(points []models.SandboxRecoveryPoint) error {
		matched, err := records.SaveRecoveryPoints(ctx, row.ID, previous, points)
		if err != nil {
			return err
		}
		if !matched {
			return errRecoveryPointsChanged
		}
		previous = slices.Clone(points)
		return nil
	}
}

func (s *Service) pruneRecoveryPoints(ctx context.Context, row *sandboxrecord.Resident, keep int) error {
	if keep > 0 && len(row.RecoveryPoints) <= keep && !slices.ContainsFunc(row.RecoveryPoints, func(p models.SandboxRecoveryPoint) bool { return p.Deleting }) {
		return nil
	}
	err := s.archives.Prune(ctx, &row.RecoveryPoints, keep, s.writeRecoveryPoints(ctx, row))
	// A newer save owns retention now. Full removal must retry before it
	// can delete the row that tracks the remaining objects.
	if keep > 0 && errors.Is(err, errRecoveryPointsChanged) {
		return nil
	}
	return err
}

func (s *Service) recordReclaimFailure(ctx context.Context, row *sandboxrecord.Resident, cause error) {
	if errors.Is(cause, sandbox.ErrPausePending) {
		return // The existing release intent will confirm the same pause.
	}
	status, probeErr := s.mgr.ProbeStatus(ctx, row.Name)
	if sandboxops.CheckSoloActivity(ctx) != nil {
		return
	}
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

func (s *Service) restoreWorkspace(ctx context.Context, extract func(context.Context, io.Reader) error, point models.SandboxRecoveryPoint) error {
	return s.archives.Restore(ctx, extract, point)
}

func (s *Service) idleDue(row *sandboxrecord.Resident, now time.Time) bool {
	return !s.reclaimIdleSince(row).Add(s.IdleTTL()).After(now)
}

// modelBusy reports control-plane turns and queued requests.
func (s *Service) modelBusy(row *sandboxrecord.Resident) bool {
	return s.isBusyRow(row) || s.soloBusy != nil && s.soloBusy(row.ID)
}

func (s *Service) recheckBeforeRelease(ctx context.Context, row *sandboxrecord.Resident, sb *sandbox.Sandbox, idleSince time.Time, automatic bool) error {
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
func (s *Service) RetryRecoveryCleanup(ctx context.Context) {
	s.sweepRecovery(ctx)
}

func (s *Service) pruneRecoveredResident(ctx context.Context, id uint) {
	if fresh, err := s.Get(id); err == nil && fresh.Status != models.SandboxStatusSaving {
		_ = s.pruneRecoveryPoints(ctx, fresh, s.keepRecoveryPoints())
	}
}

// CancelSandbox records deletion intent before attempting external cleanup.
// Its retained row is the durable retry queue if the gateway/store is down.
func (s *Service) CancelSandbox(ctx context.Context, id uint) error {
	if id == 0 {
		return nil
	}
	if err := s.soloResident.records.ClaimStoppedRelease(ctx, id); err != nil {
		return err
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
