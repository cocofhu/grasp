package resident

import (
	"context"

	"github.com/cocofhu/grasp/internal/solo"

	"github.com/cocofhu/grasp/internal/agentcatalog"
	agentapi "github.com/cocofhu/grasp/internal/agentcatalog/api"
	"github.com/cocofhu/grasp/internal/mcp"
	sandboxrecords "github.com/cocofhu/grasp/internal/sandbox"
	sandbox "github.com/cocofhu/grasp/internal/sandboxgw"
	"github.com/cocofhu/grasp/internal/sandboxops"
	"github.com/cocofhu/grasp/internal/solobackup"
	ledgerapi "github.com/cocofhu/grasp/internal/tokenledger/api"
	"github.com/cocofhu/grasp/internal/workspacechanges"
	"gorm.io/gorm"
)

// New builds the service.
func New(db *gorm.DB, mgr *sandbox.Manager, skills *agentcatalog.Service, host *mcp.Host, opts Options, ledger ledgerapi.Writer) *Service {
	s := newSandboxState(db, mgr, skills, opts, ledger)
	s.SetCodexLogins(nil)
	s.sessions = solo.ProjectSessions(db)
	s.admission = sandboxops.NewAdmission(db, s.MaxSandboxes, func(limit int) error { return sandboxops.ErrSandboxLimit{Max: limit} })
	s.archives = sandboxops.RecoveryArchives{Store: func() solobackup.Store { return s.backups }}
	sandboxRows := sandboxrecords.NewRecords(db)
	s.workspaceCapture = sandboxops.WorkspaceChanges{
		Records: sandboxRows, Sessions: s.sessions, Bind: func() workspacechanges.BindCapture { return s.changes }, Attach: s.soloHandle,
	}
	s.sweepRecovery = (sandboxops.RecoverySweep{
		Records: sandboxRows, Destroy: s.Destroy, Paused: s.invokeSoloPausedHook,
		Lock: s.lockSoloRecovery, Prune: s.pruneRecoveredResident, Load: s.loadRecoveryState, Gateway: s.Manager, Keep: s.keepRecoveryPoints,
	}).Retry
	s.idleSweep = sandboxops.IdleSweeper{
		Records: sandboxRows, Retry: s.RetryRecoveryCleanup,
		Exempt: s.idleReclaimExempt, ModelBusy: s.modelBusy, ModelIdleSince: s.modelIdleSince,
		MarkActivity: s.MarkModelActivity, ExternalBusy: s.externalBusy, Due: s.idleDue, KeepAlive: s.keepAlive,
		Trim: s.maybeTrimMemory, LockResident: s.lockSoloRecovery, Reclaim: s.Reclaim, ReclaimLocked: s.reclaimLocked,
	}
	s.startup = sandboxops.StartupReconciler{
		Records: sandboxRows, Gateway: s.Manager, Ready: s.waitProjectBridge, Settled: s.invokeSoloRecoveredHook,
	}
	s.removeResident = (sandboxops.Remover{
		LockResident: s.lockSoloRecovery, Load: s.loadRemoval,
		Gateway: s.Manager, WorkloadReleased: workloadReleasedStatus,
	}).Remove
	reclaimer := sandboxops.Reclaimer{Gateway: s.Manager, Keep: s.keepRecoveryPoints}
	s.reclaimWithGuest = reclaimer.ReclaimLocked
	s.finishSavedGuestRelease = reclaimer.FinishSavedReleaseLocked
	s.resumeGuest = (sandboxops.Resumer{Gateway: s.Manager}).EnsureRunningLocked
	if host != nil {
		var agents agentapi.Getter
		if skills != nil {
			agents = skills
		}
		s.soloScope = sandboxops.BindScope(host, sandboxops.SoloScopeSource(db, agents))
	}
	return s
}

func (s *Service) loadRecoveryState(id uint) (sandboxops.RecoveryState, error) {
	row, err := s.Get(id)
	if err != nil {
		return sandboxops.RecoveryState{}, err
	}
	_, hasArchive := row.LatestRecoveryPoint()
	return sandboxops.RecoveryState{
		Status: row.Status, Phase: row.RecoveryPhase, Kind: row.RecoveryKind,
		HasUsableArchive: hasArchive,
		FinishRelease:    func(ctx context.Context) error { return s.finishSavedRelease(ctx, row) },
	}, nil
}
