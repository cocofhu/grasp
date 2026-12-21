package resident

import (
	"context"

	"github.com/cocofhu/grasp/internal/prompts"

	"github.com/cocofhu/grasp/internal/agentcatalog"
	agentapi "github.com/cocofhu/grasp/internal/agentcatalog/api"
	"github.com/cocofhu/grasp/internal/lang"
	"github.com/cocofhu/grasp/internal/mcp"
	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/run/sandboxrecovery"
	sandboxrecords "github.com/cocofhu/grasp/internal/sandbox"
	sandboxapi "github.com/cocofhu/grasp/internal/sandbox/api"
	sandboxrecord "github.com/cocofhu/grasp/internal/sandbox/record"
	sandbox "github.com/cocofhu/grasp/internal/sandboxgw"
	"github.com/cocofhu/grasp/internal/sandboxops"
	"github.com/cocofhu/grasp/internal/solo"
	"github.com/cocofhu/grasp/internal/solobackup"
	"github.com/cocofhu/grasp/internal/soloflow"
	ledgerapi "github.com/cocofhu/grasp/internal/tokenledger/api"
	"github.com/cocofhu/grasp/internal/visitmodel"
	"github.com/cocofhu/grasp/internal/workspacechanges"
	"gorm.io/gorm"
)

// New builds the service.
func New(db *gorm.DB, mgr *sandbox.Manager, skills *agentcatalog.Service, host *mcp.Host, opts Options, ledger ledgerapi.Writer) *Service {
	s := newSandboxState(db, mgr, skills, opts, ledger)
	s.SetCodexLogins(nil)
	s.admission = sandboxops.NewAdmission(db, s.MaxSandboxes, func(limit int) error { return sandboxops.ErrSandboxLimit{Max: limit} })
	s.archives = sandboxops.RecoveryArchives{Store: func() solobackup.Store { return s.backups }}
	sandboxRows, runRows, soloRows := sandboxrecords.NewRecords(db), sandboxrecovery.New(db), solo.NewRecords(db)
	s.workspaceCapture = sandboxops.WorkspaceChanges{
		Records: sandboxRows, Runs: runRows, Solo: soloRows,
		Bind: func() workspacechanges.BindCapture { return s.changes }, Attach: s.soloHandle,
	}
	s.runResidents = sandboxops.RunResidents{
		Records: sandboxRows, Runs: runRows, Solo: soloRows,
		MarkActivity: s.MarkModelActivity, CancelTurn: s.Cancel, Destroy: s.Destroy,
	}
	s.agentLanguage = func(scope sandboxapi.AgentLanguageScope) lang.Tag {
		return sandboxops.PreviewAgentLanguage(db, scope.Solo, scope.ThreadID, scope.RunID, scope.NodeID)
	}
	s.sweepRecovery = (sandboxops.RecoverySweep{
		Records: sandboxRows, Runs: runRows, Solo: soloRows,
		CancelRun: s.CancelRunSandboxes, CancelSandbox: s.CancelSandbox, Destroy: s.Destroy, Reclaim: s.Reclaim, Paused: s.invokeSoloPausedHook,
		Lock: s.lockSoloRecovery, ClaimSolo: s.claimSoloTransition, Prune: s.pruneRecoveredResident, Load: s.loadRecoveryState,
		Gateway: s.Manager, Language: s.recoveryLanguage, Keep: s.keepRecoveryPoints,
	}).Retry
	routes := s.residentRoutes(sandboxRows, soloflow.NewResidentRouteRecords(db, sandboxRows, soloRows))
	recovery := soloflow.ResidentRecovery{
		ClaimResume: func(ctx context.Context, id uint) (context.Context, func(), error) {
			return sandboxops.SoloResume(db, id).Claim(ctx)
		},
		LaunchActive: func(ctx context.Context, name string) (bool, error) {
			return sandboxops.SoloLaunch(db, name).Active(ctx)
		},
		Records: sandboxRows, Sessions: soloRows, Closed: errSoloClosed, Stopped: errSoloStopped,
		Gateway: s.Manager, Get: s.Get, EnsureLocked: s.resumeResidentLocked,
		Lock: s.lockSoloRecovery, Busy: func(id uint) bool { return s.soloBusy != nil && s.soloBusy(id) },
		Paused: s.invokeSoloPausedHook, Recovered: s.invokeSoloRecoveredHook, Drop: s.destroyLocalSandbox,
		ResumeFailed: s.invokeSoloResumeFailedHook,
		Language:     s.Language, RowLanguage: s.rowLanguage, RenderFailure: prompts.StoredFailureText,
		BridgeOverride: func() func(context.Context, *sandbox.Sandbox) error { return s.soloBridgeReady },
	}
	open := soloflow.ResidentOpening{
		TrackLaunch: func(ctx context.Context, name string) (context.Context, func(), error) {
			return sandboxops.SoloLaunch(db, name).TrackWorker(ctx)
		},
		FindAgent: routes.FindAgent, Effective: s.effectiveAgent, Bindings: s.currentBindingFingerprints,
		Select: func(agent agentapi.Agent, configurationID string) (agentapi.Agent, error) {
			return visitmodel.SelectConfiguration(db, agent, configurationID)
		},
		ArtifactRunID: func(sessionID string) string {
			return models.SoloArtifactRunPrefix + sanitizeID(sessionID) + "-" + randID()
		},
		WorkflowToken: runRows.WorkflowMCPToken,
		MCPEndpoint:   func() string { return s.mcpEndpoint }, RepositoryURL: firstRepoURL,
		Admit:    s.admitSoloOpening,
		Activate: routes.Activate,
		Start: func(ctx context.Context, start soloflow.ResidentStart) {
			s.startOwnedContainer(ctx, start.ID, start.Name, start.Profile, start.SessionID, start.RunID, start.Token, start.MCP, start.Agent, agentContainerExtra{
				Repos: start.Repos, Language: start.Language, Resident: true, OnEnv: start.OnEnv, OnReady: start.OnReady, OnFail: start.OnFail,
				InitialChatModel: start.Model, InitialChatReasoningEffort: start.Effort, InitialChatServiceTier: start.Tier,
			})
		},
	}
	s.soloResident = soloResidentPorts{
		records: soloRows, recovery: recovery, align: routes.Align, useAgent: routes.UseAgent, open: open.Open, platformMCP: routes.PlatformMCP, reconcile: recovery.Reconcile,
		workflowEnv: runRows.WorkflowEnvironment,
		appliedAgent: func(row *sandboxrecord.Resident, live *liveSandbox, agent agentapi.Agent) (agentapi.Agent, error) {
			if live != nil {
				return routes.AppliedAgent(row, live.soloRouteAgent, agent)
			}
			return routes.AppliedAgent(row, nil, agent)
		},
	}
	s.idleSweep = sandboxops.IdleSweeper{
		Records: sandboxRows, Retry: s.RetryRecoveryCleanup,
		Exempt: s.idleReclaimExempt, ModelBusy: s.modelBusy, ModelIdleSince: s.modelIdleSince,
		MarkActivity: s.MarkModelActivity, ExternalBusy: s.externalBusy, Due: s.idleDue, KeepAlive: s.keepAlive,
		Trim: s.maybeTrimMemory, LockResident: s.lockSoloRecovery, Reclaim: s.Reclaim, ReclaimLocked: s.reclaimLocked,
	}
	s.startup = sandboxops.StartupReconciler{
		Records: sandboxRows, Gateway: s.Manager, ReconcileSolo: s.soloResident.reconcile,
		Archive: s.archiveLog, Cancel: s.CancelSandbox,
	}
	s.launcher = sandboxLaunchAdapter{service: s}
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
		Name: row.Name, CleanupPending: row.CleanupPending,
		Purpose: row.Purpose, Status: row.Status, Phase: row.RecoveryPhase, Kind: row.RecoveryKind,
		HasUsableArchive: hasArchive,
		FinishRelease:    func(ctx context.Context) error { return s.finishSavedRelease(ctx, row) },
	}, nil
}

func (s *Service) recoveryLanguage(row sandboxrecord.RecoveryCandidate) lang.Tag {
	return s.agentLanguage(sandboxapi.AgentLanguageScope{
		Solo: row.Purpose == models.SandboxPurposeSolo, ThreadID: row.ThreadID, RunID: row.RunID, NodeID: row.NodeID,
	})
}
