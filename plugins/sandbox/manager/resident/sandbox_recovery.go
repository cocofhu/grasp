package resident

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"time"

	"gorm.io/gorm"

	apperr "github.com/cocofhu/grasp/kernel/errors"
	"github.com/cocofhu/grasp/kernel/i18n"
	sandboxcodes "github.com/cocofhu/grasp/plugins/sandbox/api/errcodes"
	"github.com/cocofhu/grasp/plugins/sandbox/gateway"
	sandboxmsg "github.com/cocofhu/grasp/plugins/sandbox/messages"
	sandboxrecord "github.com/cocofhu/grasp/plugins/sandbox/records/api/record"
	"github.com/cocofhu/grasp/plugins/sandbox/records/api/sandboxstate"
	sandboxrecords "github.com/cocofhu/grasp/plugins/sandbox/records/api/storage"
	"github.com/cocofhu/grasp/plugins/storage/objectstore"
)

func (s *Service) SetBackupStore(store objectstore.Store) { s.backups = store }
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

func (s *Service) saveWorkspace(ctx context.Context, row *sandboxrecord.Resident, sb *gateway.Sandbox) error {
	err := s.archives.Save(ctx, row.ID, &row.RecoveryPoints, sb.ArchiveWorkspace, s.writeRecoveryPoints(row.ID, row.WorkspaceLeases.Writer))
	if errors.Is(err, objectstore.ErrTooLarge) {
		return apperr.Wrap(err, http.StatusConflict, sandboxcodes.SandboxBackupTooLarge,
			"The workspace backup exceeds sandbox_backup.max_bytes. The sandbox is still running. Check retained worktrees with /opt/grasp-runtime/current/scripts/retained-worktrees.py before retrying.", nil)
	}
	return err
}

func (s *Service) verifyRecoveryPoint(ctx context.Context, point sandboxrecord.RecoveryPoint) error {
	return s.archives.Verify(ctx, point)
}

func (s *Service) writeRecoveryPoints(id uint, owner string) func([]sandboxrecord.RecoveryPoint) error {
	return func(points []sandboxrecord.RecoveryPoint) error {
		return sandboxrecords.NewRecords(s.db).SaveRecoveryPoints(id, owner, points)
	}
}

func (s *Service) pruneRecoveryPoints(ctx context.Context, row *sandboxrecord.Resident, keep int) error {
	return s.archives.Prune(ctx, &row.RecoveryPoints, keep, s.writeRecoveryPoints(row.ID, row.WorkspaceLeases.Writer))
}

func (s *Service) recordReclaimFailure(ctx context.Context, row *sandboxrecord.Resident, cause error) {
	if errors.Is(cause, gateway.ErrPausePending) {
		return // The existing release intent will confirm the same pause.
	}
	status, probeErr := s.mgr.ProbeStatus(ctx, row.Name)
	next := "saving"
	if probeErr == nil && status == string(sandboxstate.SandboxObservationRunning) && row.RecoveryPhase != sandboxstate.SandboxRecoveryPhaseReleasing {
		next = "running"
	}
	if probeErr == nil && row.RecoveryPhase == sandboxstate.SandboxRecoveryPhaseReleasing && workloadReleasedStatus(status) {
		next = "stopped"
	}
	// Preserve the incomplete operation even if the provider confirms compute
	// has stopped. Releasing quota is not a claim that its backup cleanup or
	// physical storage reclamation has completed; wake must finish this intent.
	message := sandboxmsg.StoredFailureText(i18n.EN, i18n.NewError(sandboxmsg.StatusReclaimIncomplete, i18n.Args{"Detail": cause}))
	err := sandboxrecords.NewRecords(s.db).RecordReclaimFailure(row.ID, row.WorkspaceLeases.Writer, row.RecoveryPhase, next, message)
	if err == nil && next == string(sandboxstate.SandboxStatusStopped) {
		s.teardownLive(row.ID)
	}
}

func (s *Service) restoreWorkspace(ctx context.Context, extract func(context.Context, io.Reader) error, point sandboxrecord.RecoveryPoint) error {
	return s.archives.Restore(ctx, extract, point)
}

func (s *Service) idleDue(row *sandboxrecord.Resident, now time.Time) bool {
	ttl, err := s.sharedIdleTTL(context.Background())
	return err == nil && !s.reclaimIdleSince(row).Add(ttl).After(now)
}

func (s *Service) sharedIdleTTL(ctx context.Context) (time.Duration, error) {
	return s.policy.IdleTTL(ctx, s.IdleTTL())
}

// modelBusy reports control-plane turns and queued requests.
func (s *Service) modelBusy(row *sandboxrecord.Resident) bool {
	s.mu.Lock()
	used := s.projectUses[row.ID] > 0
	s.mu.Unlock()
	return used || s.conversationBusy != nil && s.conversationBusy(row.ID)
}

func (s *Service) recheckBeforeRelease(ctx context.Context, row *sandboxrecord.Resident, sb *gateway.Sandbox, idleSince time.Time, idleOnly bool) error {
	if err := s.checkGuestActivity(ctx, row.ID, sb, row.RecoveryKind); err != nil {
		return err
	}
	// The Runner probe can wait for several Workers. Read the shared
	// queue and policy again after that I/O, just before authorizing Stop.
	return s.recheckReleasePolicy(row, idleSince, idleOnly)
}

func (s *Service) recheckReleasePolicy(row *sandboxrecord.Resident, idleSince time.Time, idleOnly bool) error {
	fresh, err := s.Get(row.ID)
	if err != nil {
		return err
	}
	if s.modelBusy(fresh) || s.modelIdleSince(fresh).After(idleSince) {
		return workspaceWriteConflict()
	}
	if idleOnly && fresh.KeepAlive {
		return errors.New("automatic reclaim was disabled while saving")
	}
	if idleOnly && s.externalInUse(fresh) {
		return workspaceWriteConflict()
	}
	return nil
}

// A native snapshot suspends detached services with the guest. File backups
// must protect possible writers. Only a model turn restarts the idle clock.
func (s *Service) checkGuestActivity(ctx context.Context, id uint, sb *gateway.Sandbox, kind sandboxstate.SandboxRecoveryKind) error {
	state, err := sb.ProbeActivity(ctx)
	if err != nil {
		return fmt.Errorf("check guest activity: %w", err)
	}
	if state.Model {
		s.MarkModelActivity(id)
		return workspaceWriteConflict()
	}
	if state.Interaction || state.Background && kind != sandboxstate.SandboxRecoveryKindSnapshot {
		return workspaceWriteConflict()
	}
	return nil
}

// RetryRecoveryCleanup retires expired inputs and retries authorized cleanup.
func (s *Service) RetryRecoveryCleanup(ctx context.Context) {
	s.sweepRecovery(ctx)
	s.mgr.SweepBundles(ctx)
}

func (s *Service) pruneRecoveredResident(ctx context.Context, id uint) {
	ctx, owner, release, err := s.holdWriter(ctx, id)
	if err != nil {
		return
	}
	defer release()
	if fresh, err := s.Get(id); err == nil && fresh.WorkspaceLeases.Writer == owner {
		_ = s.pruneRecoveryPoints(ctx, fresh, s.keepRecoveryPoints())
	}
}

// CancelSandbox records deletion intent before attempting external cleanup.
// Its retained row is the durable retry queue if the gateway/store is down.
func (s *Service) CancelSandbox(ctx context.Context, id uint) error {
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
	err = s.Destroy(ctx, id)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil
	}
	return err
}
