package resident

import (
	"context"
	"errors"

	agentapi "github.com/cocofhu/grasp/plugins/agent/catalog/api"
	"github.com/cocofhu/grasp/plugins/identity/usage/api/usageinput"
	mcp "github.com/cocofhu/grasp/plugins/mcp/host"
	"github.com/cocofhu/grasp/plugins/sandbox/gateway"
	sandboxops "github.com/cocofhu/grasp/plugins/sandbox/manager"
	sandboxrecords "github.com/cocofhu/grasp/plugins/sandbox/records/api/storage"
	"github.com/cocofhu/grasp/plugins/storage/objectstore"
)

// New builds the service.
func New(stores sandboxops.ResidentStores, mgr *gateway.Manager, skills agentapi.RuntimeProfiles, host *mcp.Host, opts Options, usage usageinput.Reporter) *Service {
	db := stores.DB
	s := newSandboxState(db, mgr, skills, opts, usage)
	s.SetCodexLogins(nil)
	s.sessions, s.policy = stores.Sessions, stores.Capacity
	s.admission = sandboxops.NewAdmission(db, s.policy, s.MaxSandboxes, func(limit int) error { return sandboxops.ErrSandboxLimit{Max: limit} })
	s.archives = sandboxops.RecoveryArchives{Store: func() objectstore.Store { return s.backups }}
	sandboxRows := sandboxrecords.NewRecords(db)
	s.sweepRecovery = (sandboxops.RecoverySweep{
		Records: sandboxRows, Destroy: s.Destroy, Paused: s.invokeConversationPausedHook,
		Claim: s.holdWriter,
		Lock:  s.lockSandboxRecovery, Prune: s.pruneRecoveredResident, Load: s.loadRecoveryState, Gateway: s.Manager, Keep: s.keepRecoveryPoints,
	}).Retry
	s.idleSweep = sandboxops.IdleSweeper{
		Records: sandboxRows, Retry: s.RetryRecoveryCleanup,
		Exempt: s.idleReclaimExempt, ModelBusy: s.modelBusy, ModelIdleSince: s.modelIdleSince,
		MarkActivity: s.MarkModelActivity, ExternalBusy: s.externalInUse, Due: s.idleDue,
		Trim: s.maybeTrimMemory, LockResident: s.lockSandboxRecovery, ReclaimLocked: s.reclaimLocked,
	}
	s.startup = sandboxops.StartupReconciler{
		Records: sandboxRows, Gateway: s.Manager, Ready: s.waitProjectBridge, Settled: s.invokeConversationRecoveredHook,
	}
	s.removeResident = (sandboxops.Remover{
		LockResident: s.lockRemoval, Load: s.loadRemoval,
		Gateway: s.Manager, WorkloadReleased: workloadReleasedStatus,
	}).Remove
	reclaimer := sandboxops.Reclaimer{Gateway: s.Manager, Keep: s.keepRecoveryPoints}
	s.reclaimWithGuest = reclaimer.ReclaimLocked
	s.finishSavedGuestRelease = reclaimer.FinishSavedReleaseLocked
	s.resumeGuest = (sandboxops.Resumer{Gateway: s.Manager}).EnsureRunningLocked
	if host != nil {
		host.AddScopeSource(sandboxops.SessionScopeSource(stores, skills))
		s.tools = host
	}
	return s
}

func (s *Service) loadRecoveryState(id uint, owner string) (sandboxops.RecoveryState, error) {
	row, err := s.Get(id)
	if err != nil {
		return sandboxops.RecoveryState{}, err
	}
	if owner == "" || row.CleanupPending || row.WorkspaceLeases.Writer != owner {
		return sandboxops.RecoveryState{}, errors.New("sandbox recovery lease lost")
	}
	return sandboxops.RecoveryState{
		Name: row.Name, Status: row.Status, Phase: row.RecoveryPhase, Kind: row.RecoveryKind,
		FinishRelease: func(ctx context.Context) error { return s.finishSavedRelease(ctx, row) },
	}, nil
}
