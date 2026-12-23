package sandboxops

import (
	"context"

	"github.com/cocofhu/grasp/internal/lang"
	"github.com/cocofhu/grasp/internal/prompts"
	"github.com/cocofhu/grasp/plugins/sandbox/gateway"
	sandboxmsg "github.com/cocofhu/grasp/plugins/sandbox/messages"
	sandboxrecord "github.com/cocofhu/grasp/plugins/sandbox/records/api/record"
	"github.com/cocofhu/grasp/plugins/sandbox/records/api/sandboxstate"
	sandboxrecords "github.com/cocofhu/grasp/plugins/sandbox/records/api/storage"
)

// RecoverySweep operates on saved cleanup and recovery intent after a restart
// or a failed attempt. It uses the resident's original per-guest lock to prune.
type RecoverySweep struct {
	Records sandboxrecords.Records

	Destroy func(context.Context, uint) error
	Paused  func(uint)
	Load    func(uint, string) (RecoveryState, error)
	Claim   func(context.Context, uint) (context.Context, string, func(), error)
	Gateway func() *gateway.Manager
	Keep    func() int
	Lock    func(context.Context, uint) (func(), error)
	Prune   func(context.Context, uint)
}

func (s RecoverySweep) Retry(ctx context.Context) {
	rows, err := s.Records.RecoveryCandidates()
	if err != nil {
		return
	}
	for _, row := range rows {
		if ctx.Err() != nil {
			return
		}
		if row.CleanupPending {
			_ = s.Destroy(ctx, row.ID)
			continue
		}
		if row.Status == sandboxstate.SandboxStatusSaving || row.Status == sandboxstate.SandboxStatusResuming || row.Phase == sandboxstate.SandboxRecoveryPhaseReleasing {
			s.reconcile(ctx, row)
			continue
		}
		if !needsPrune(row.RecoveryPoints, s.Keep()) {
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

// RecoveryState is read while holding the resident lock.
type RecoveryState struct {
	Name          string
	Status        sandboxstate.SandboxStatus
	Phase         sandboxstate.SandboxRecoveryPhase
	Kind          sandboxstate.SandboxRecoveryKind
	FinishRelease func(context.Context) error
}

// reconcile observes a process exit between the gateway operation and the
// local commit. It never replays a destructive save.
func (s RecoverySweep) reconcile(ctx context.Context, row sandboxrecord.RecoveryCandidate) {
	unlock, err := s.Lock(ctx, row.ID)
	if err != nil {
		return
	}
	defer unlock()
	ctx, owner, release, err := s.Claim(ctx, row.ID)
	if err != nil {
		return
	}
	defer release()
	fresh, err := s.Load(row.ID, owner)
	if err != nil || fresh.Name != row.Name || fresh.Status != row.Status || fresh.Phase != row.Phase {
		return
	}
	if fresh.Phase == sandboxstate.SandboxRecoveryPhaseReleasing {
		if err := fresh.FinishRelease(ctx); err != nil {
			return
		}
		s.Paused(row.ID)
		return
	}
	s.reconcileObserved(ctx, row, fresh, owner)
}

func (s RecoverySweep) reconcileObserved(ctx context.Context, row sandboxrecord.RecoveryCandidate, fresh RecoveryState, owner string) {
	observed, err := s.Gateway().ProbeStatus(ctx, row.Name)
	if err != nil {
		return
	}
	kind, err := s.Gateway().RecoveryKind(ctx, row.Name)
	if err != nil {
		return
	}
	status := sandboxstate.SandboxObservationError
	if observed == string(sandboxstate.SandboxObservationStopped) || observed == string(sandboxstate.SandboxObservationExited) {
		if fresh.Status == sandboxstate.SandboxStatusSaving && fresh.Kind == sandboxstate.SandboxRecoveryKindFiles {
			return // No durable release intent: an older archive cannot authorize deletion.
		}
		// A stopped guest may retain files newer than its recovery point.
		// Only a durable release intent can authorize destroying that guest.
		status = sandboxstate.SandboxObservationStopped
	}
	// Only a successful live probe confirms that recovery has no compute
	// to account for. Retain the original recovery point for a later retry.
	if row.Status == sandboxstate.SandboxStatusResuming && observed == string(sandboxstate.SandboxObservationNotFound) {
		status = sandboxstate.SandboxObservationStopped
	}
	if row.Status == sandboxstate.SandboxStatusSaving && observed == string(sandboxstate.SandboxObservationRunning) {
		status = sandboxstate.SandboxObservationRunning
	}
	if row.Status == sandboxstate.SandboxStatusSaving && status == sandboxstate.SandboxObservationError {
		return // Uncertain archive state stays retryable and continues to occupy capacity.
	}
	if row.Status == sandboxstate.SandboxStatusResuming && kind == sandboxstate.SandboxRecoveryKindSnapshot && observed == string(sandboxstate.SandboxObservationRunning) {
		status = sandboxstate.SandboxObservationRunning
	}
	message := prompts.Text(lang.Default, sandboxmsg.StatusRestartReconciled, nil)
	if err := s.Records.ReconcileRecovery(row.ID, owner, row.Status, kind, string(status), message); err != nil {
		return
	}
	if status == sandboxstate.SandboxObservationStopped {
		s.Paused(row.ID)
	}
}
