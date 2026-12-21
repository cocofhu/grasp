package sandboxops

import (
	"context"

	"github.com/cocofhu/grasp/internal/gateway"
	"github.com/cocofhu/grasp/internal/lang"
	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/prompts"
	sandboxrecord "github.com/cocofhu/grasp/internal/sandbox/api/record"
	sandboxrecords "github.com/cocofhu/grasp/internal/sandbox/api/storage"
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
		if row.Status == models.SandboxStatusSaving || row.Status == models.SandboxStatusResuming || row.Phase == models.SandboxRecoveryPhaseReleasing {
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
	Name             string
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
	ctx, owner, release, err := s.Claim(ctx, row.ID)
	if err != nil {
		return
	}
	defer release()
	fresh, err := s.Load(row.ID, owner)
	if err != nil || fresh.Name != row.Name || fresh.Status != row.Status || fresh.Phase != row.Phase {
		return
	}
	if fresh.Phase == models.SandboxRecoveryPhaseReleasing {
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
	status := models.SandboxObservationError
	if observed == string(models.SandboxObservationStopped) || observed == string(models.SandboxObservationExited) {
		if fresh.Status == models.SandboxStatusSaving && fresh.Kind == models.SandboxRecoveryKindFiles {
			return // No durable release intent: an older archive cannot authorize deletion.
		}
		if kind == models.SandboxRecoveryKindFiles && fresh.HasUsableArchive {
			if s.Records.CheckWorkspace(ctx, row.ID, owner) != nil || s.Gateway().Stop(ctx, row.Name, s.Keep()) != nil {
				return
			}
		}
		// Standard E2B can pause independently of Grasp. Observe that state
		// without manufacturing a new recovery point. Start owns readiness.
		status = models.SandboxObservationStopped
	}
	// Only a successful live probe confirms that recovery has no compute
	// to account for. Retain the original recovery point for a later retry.
	if row.Status == models.SandboxStatusResuming && observed == string(models.SandboxObservationNotFound) {
		status = models.SandboxObservationStopped
	}
	if row.Status == models.SandboxStatusSaving && observed == string(models.SandboxObservationRunning) {
		status = models.SandboxObservationRunning
	}
	if row.Status == models.SandboxStatusSaving && status == models.SandboxObservationError {
		return // Uncertain archive state stays retryable and continues to occupy capacity.
	}
	if row.Status == models.SandboxStatusResuming && kind == models.SandboxRecoveryKindSnapshot && observed == string(models.SandboxObservationRunning) {
		status = models.SandboxObservationRunning
	}
	message := prompts.Text(lang.Default, prompts.StatusRestartReconciled, nil)
	if err := s.Records.ReconcileRecovery(row.ID, owner, row.Status, kind, string(status), message); err != nil {
		return
	}
	if status == models.SandboxObservationStopped {
		s.Paused(row.ID)
	}
}
