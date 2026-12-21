package sandboxops

import (
	"context"

	"github.com/cocofhu/grasp/internal/lang"
	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/prompts"
	"github.com/cocofhu/grasp/internal/run/sandboxrecovery"
	sandboxrecords "github.com/cocofhu/grasp/internal/sandbox"
	sandboxrecord "github.com/cocofhu/grasp/internal/sandbox/record"
	sandbox "github.com/cocofhu/grasp/internal/sandboxgw"
	"github.com/cocofhu/grasp/internal/solo"
)

// RecoverySweep operates on saved cleanup and recovery intent after a restart
// or a failed attempt. It uses the resident's original per-guest lock to prune.
type RecoverySweep struct {
	Records *sandboxrecords.Records
	Runs    *sandboxrecovery.Reader
	Solo    *solo.Records

	CancelRun     func(context.Context, string) error
	CancelSandbox func(context.Context, uint) error
	Destroy       func(context.Context, uint) error
	Reclaim       func(context.Context, uint) error
	Paused        func(uint)
	Load          func(uint) (RecoveryState, error)
	Gateway       func() *sandbox.Manager
	Language      func(sandboxrecord.RecoveryCandidate) lang.Tag
	Keep          func() int
	Lock          func(context.Context, uint) (func(), error)
	Prune         func(context.Context, uint)
	ClaimSolo     func(context.Context, uint) (context.Context, func(), error)
}

func (s RecoverySweep) Retry(ctx context.Context) {
	rows, err := s.Records.RecoveryCandidates()
	if err != nil {
		return
	}
	closed := s.closedSoloBindings(ctx, rows)
	cancelledRuns := make(map[string]bool)
	for _, row := range rows {
		if ctx.Err() != nil {
			return
		}
		if row.Purpose == models.SandboxPurposeRun && !row.CleanupPending {
			if cancelledRuns[row.RunID] {
				continue
			}
			if s.Runs.Cancelled(row.RunID) {
				_ = s.CancelRun(ctx, row.RunID)
				cancelledRuns[row.RunID] = true
				continue
			}
		}
		if row.CleanupPending {
			_ = s.Destroy(ctx, row.ID)
			continue
		}
		if row.Purpose == models.SandboxPurposeSolo && s.retrySolo(ctx, row, closed) {
			continue
		}
		if row.Status == models.SandboxStatusSaving || row.Status == models.SandboxStatusResuming || row.Phase == models.SandboxRecoveryPhaseReleasing {
			s.reconcile(ctx, row)
			continue
		}
		if !row.HasRecoveryPoints {
			continue
		}
		unlock, err := s.Lock(ctx, row.ID)
		if err != nil {
			return
		}
		s.Prune(ctx, row.ID)
		unlock()
	}
}

// closedSoloBindings collects close decisions in a single query per sweep.
func (s RecoverySweep) closedSoloBindings(ctx context.Context, rows []sandboxrecord.RecoveryCandidate) map[string]uint {
	var ids []uint
	for _, row := range rows {
		if row.Purpose == models.SandboxPurposeSolo && !row.CleanupPending {
			ids = append(ids, row.ID)
		}
	}
	closed, err := s.Solo.ClosedSandboxBindings(ctx, ids)
	if err != nil {
		// A failed lookup cannot authorize cancellation. Already pending
		// cleanup and unrelated recovery can still proceed.
		return nil
	}
	return closed
}

// retrySolo repairs interrupted closes and manual stops.
func (s RecoverySweep) retrySolo(ctx context.Context, row sandboxrecord.RecoveryCandidate, closed map[string]uint) bool {
	// Close may have committed before saving cleanup_pending failed.
	// Retry through the same cancellation path that first records intent.
	if id, ok := closed[row.ThreadID]; ok && id == row.ID {
		_ = s.CancelSandbox(ctx, row.ID)
		return true
	}
	switch row.Status {
	case models.SandboxStatusStopped:
		// A crash or failed prune may leave the session side of a
		// completed manual stop pending.
		if row.Phase == models.SandboxRecoveryPhaseUnset && s.confirmStopped(ctx, row.ID) {
			s.Paused(row.ID)
		}
	case models.SandboxStatusRunning:
		if stop, ok := s.Solo.PendingSandboxStop(ctx, row.ID); ok {
			_ = s.Reclaim(s.Solo.WithManualStop(ctx, stop), row.ID)
			return true
		}
	default:
		// Other statuses continue through the common recovery sweep.
	}
	return false
}

// The candidate list can predate a full stop and resume. Capture the
// pending request first, then verify its release before confirming it.
func (s RecoverySweep) confirmStopped(ctx context.Context, id uint) bool {
	stop, pending := s.Solo.PendingSandboxStop(ctx, id)
	if !pending {
		return false
	}
	guest, err := s.Records.Get(id)
	return err == nil && !guest.CleanupPending && guest.Status == models.SandboxStatusStopped &&
		guest.RecoveryPhase == models.SandboxRecoveryPhaseUnset && s.Solo.CompleteStop(stop)
}

// RecoveryState is read while holding the resident lock.
type RecoveryState struct {
	Name             string
	CleanupPending   bool
	Purpose          models.SandboxPurpose
	Status           models.SandboxStatus
	Phase            models.SandboxRecoveryPhase
	Kind             models.SandboxRecoveryKind
	HasUsableArchive bool
	FinishRelease    func(context.Context) error
}

// reconcile observes a process exit between the gateway operation and the
// local commit. It never replays a destructive save.
func (s RecoverySweep) reconcile(ctx context.Context, row sandboxrecord.RecoveryCandidate) {
	unlock, err := s.Lock(ctx, row.ID)
	if err != nil {
		return
	}
	defer unlock()
	if row.Purpose == models.SandboxPurposeSolo {
		owned, release, err := s.ClaimSolo(ctx, row.ID)
		if err != nil {
			return
		}
		defer release()
		ctx = owned
	}
	fresh, err := s.Load(row.ID)
	if err != nil || fresh.CleanupPending || fresh.Name != row.Name || fresh.Status != row.Status || fresh.Phase != row.Phase {
		return
	}
	if fresh.Phase == models.SandboxRecoveryPhaseReleasing {
		if err := fresh.FinishRelease(ctx); err != nil {
			return
		}
		if fresh.Purpose == models.SandboxPurposeSolo {
			s.confirmStopped(ctx, row.ID)
			s.Paused(row.ID)
		}
		return
	}
	s.reconcileObserved(ctx, row, fresh)
}

func (s RecoverySweep) reconcileObserved(ctx context.Context, row sandboxrecord.RecoveryCandidate, fresh RecoveryState) {
	observed, err := s.Gateway().ProbeStatus(ctx, row.Name)
	if err != nil {
		return
	}
	kind, err := s.Gateway().RecoveryKind(ctx, row.Name)
	if err != nil {
		return
	}
	status := models.SandboxObservationError
	if observed == string(models.SandboxObservationStopped) || observed == string(models.SandboxObservationExited) {
		if fresh.Status == models.SandboxStatusSaving && fresh.Kind == models.SandboxRecoveryKindFiles {
			return // No durable release intent: an older archive cannot authorize deletion.
		}
		if kind == models.SandboxRecoveryKindFiles {
			if !fresh.HasUsableArchive || CheckSoloActivity(ctx) != nil || s.Gateway().Stop(ctx, row.Name, s.Keep()) != nil {
				return
			}
		}
		// Standard E2B can pause independently of Grasp. Observe that state
		// without manufacturing a new recovery point. Start owns readiness.
		status = models.SandboxObservationStopped
	}
	if row.Status == models.SandboxStatusSaving && observed == string(models.SandboxObservationRunning) {
		status = models.SandboxObservationRunning
	}
	if row.Status == models.SandboxStatusSaving && status == models.SandboxObservationError {
		return // Uncertain archive state stays retryable and continues to occupy capacity.
	}
	if row.Status == models.SandboxStatusResuming && kind == models.SandboxRecoveryKindSnapshot {
		if observed == string(models.SandboxObservationRunning) {
			status = models.SandboxObservationRunning
		} else if observed == string(models.SandboxObservationNotFound) {
			// The provider confirmed there is no compute left to charge.
			// Keep the session binding so the resume worker reports the loss.
			status = models.SandboxObservationStopped
		}
	}
	if CheckSoloActivity(ctx) != nil {
		return
	}
	message := prompts.Text(s.Language(row), prompts.StatusRestartReconciled, nil)
	if err := s.Records.ReconcileRecovery(row, kind, status, message); err != nil {
		return
	}
	if row.Purpose == models.SandboxPurposeSolo {
		sessionStatus := models.SoloStatusStopped
		if status == models.SandboxObservationRunning {
			sessionStatus = models.SoloStatusRunning
		}
		s.Solo.ReconcileSandboxStop(row.ID, sessionStatus)
		s.Paused(row.ID)
	}
}
