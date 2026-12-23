package resident

import (
	"context"
	"errors"
	"time"

	"gorm.io/gorm"

	agentapi "github.com/cocofhu/grasp/plugins/agent/catalog/api"
	conversationrecords "github.com/cocofhu/grasp/plugins/conversation/records/api/storage"
	ledgerapi "github.com/cocofhu/grasp/plugins/identity/usage/api"
	mcp "github.com/cocofhu/grasp/plugins/mcp/host"
	captureapi "github.com/cocofhu/grasp/plugins/projects/workspaces/api/changes/capture"
	"github.com/cocofhu/grasp/plugins/sandbox/gateway"
	sandboxops "github.com/cocofhu/grasp/plugins/sandbox/manager"
	sandboxrecords "github.com/cocofhu/grasp/plugins/sandbox/records/api/storage"
	"github.com/cocofhu/grasp/plugins/storage/objectstore"
)

// New builds the service.
func New(db *gorm.DB, mgr *gateway.Manager, skills agentapi.RuntimeProfiles, host *mcp.Host, opts Options, ledger ledgerapi.Writer) *Service {
	s := newSandboxState(db, mgr, skills, opts, ledger)
	s.SetCodexLogins(nil)
	s.sessions = conversationrecords.ProjectSessions(db)
	s.admission = sandboxops.NewAdmission(db, s.MaxSandboxes, func(limit int) error { return sandboxops.ErrSandboxLimit{Max: limit} })
	s.archives = sandboxops.RecoveryArchives{Store: func() objectstore.Store { return s.backups }}
	sandboxRows := sandboxrecords.NewRecords(db)
	s.workspaceCapture = sandboxops.WorkspaceChanges{
		Records: sandboxRows, Sessions: s.sessions, Bind: func() captureapi.BindCapture { return s.changes }, Attach: s.conversationHandle,
	}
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
		host.AddScopeSource(sandboxops.SessionScopeSource(db, skills))
		s.tools = host
	}
	return s
}

func (s *Service) loadRecoveryState(id uint, owner string) (sandboxops.RecoveryState, error) {
	row, err := s.Get(id)
	if err != nil {
		return sandboxops.RecoveryState{}, err
	}
	if row.CleanupPending || row.WorkspaceLeases.Writer != owner || !row.WorkspaceLeases.Releasing(time.Now()) {
		return sandboxops.RecoveryState{}, errors.New("sandbox recovery lease lost")
	}
	return sandboxops.RecoveryState{
		Name: row.Name, Status: row.Status, Phase: row.RecoveryPhase, Kind: row.RecoveryKind,
		FinishRelease: func(ctx context.Context) error { return s.finishSavedRelease(ctx, row) },
	}, nil
}
