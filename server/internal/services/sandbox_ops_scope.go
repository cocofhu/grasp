package services

import (
	"github.com/cocofhu/grasp/internal/agentcatalog"
	agentapi "github.com/cocofhu/grasp/internal/agentcatalog/api"
	"github.com/cocofhu/grasp/internal/mcp"
	sandbox "github.com/cocofhu/grasp/internal/sandboxgw"
	"github.com/cocofhu/grasp/internal/sandboxops"
	"github.com/cocofhu/grasp/internal/solobackup"
	ledgerapi "github.com/cocofhu/grasp/internal/tokenledger/api"
	"gorm.io/gorm"
)

// NewSandboxService builds the service.
func NewSandboxService(db *gorm.DB, mgr *sandbox.Manager, skills *agentcatalog.Service, host *mcp.Host, opts SandboxOptions, ledger ledgerapi.Writer) *SandboxService {
	s := newSandboxState(db, mgr, skills, opts, ledger)
	s.SetCodexLogins(nil)
	s.admission = sandboxops.NewAdmission(db, s.MaxSandboxes, func(limit int) error { return ErrSandboxLimit{Max: limit} })
	s.archives = sandboxops.RecoveryArchives{Store: func() solobackup.Store { return s.backups }}
	s.soloResident = soloResidentPorts{
		language:     soloSessionLanguage,
		appliedAgent: s.appliedSoloAgent,
		platformMCP:  s.soloPlatformSpecs,
		reconcile:    s.reconcileSoloSandbox,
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
		s.soloScope = sandboxops.BindScope(host, SandboxScopes(db, agents))
	}
	return s
}
