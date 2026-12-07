package services

import (
	"time"

	"github.com/cocofhu/grasp/internal/mcp"
	"github.com/cocofhu/grasp/internal/models"
	sandbox "github.com/cocofhu/grasp/internal/sandboxgw"
	ledgerapi "github.com/cocofhu/grasp/internal/tokenledger/api"
	"gorm.io/gorm"
)

// NewSandboxService builds the service.
func NewSandboxService(db *gorm.DB, mgr *sandbox.Manager, skills *AgentService, host *mcp.Host, opts SandboxOptions, ledger ledgerapi.Writer) *SandboxService {
	if opts.IdleTTL <= 0 {
		opts.IdleTTL = 6 * time.Hour
	}
	if opts.Max <= 0 {
		opts.Max = 15
	}
	s := &SandboxService{
		db: db, mgr: mgr, skills: skills, host: host, ledger: ledger,
		shared:               opts.SharedAgent,
		profilesRoot:         opts.ProfilesRoot,
		mcpEndpoint:          opts.MCPEndpoint,
		env:                  opts.Env,
		credentialReferences: opts.CredentialReferences,
		modelBinding:         opts.ModelBinding,
		selectedCredential:   opts.SelectedCredential,
		gitCredential:        opts.GitCredential,
		project:              opts.Project,
		live:                 map[uint]*liveSandbox{},
		runActive:            map[string]bool{},
		runTasks:             map[string]int{},
		modelActive:          map[uint]time.Time{},
		memoryTrims:          map[uint]*memoryTrimState{},
		memoryTrim:           opts.MemoryTrim,
		recoveryKinds:        map[uint]models.SandboxRecoveryKind{},
	}
	s.idleTTL.Store(int64(opts.IdleTTL))
	s.max.Store(int64(opts.Max))
	s.backupKeep.Store(1)
	if host != nil {
		var agents AgentGetter
		if skills != nil {
			agents = skills
		}
		host.AddScopeSource(SandboxScopes(db, agents))
	}
	return s
}

// releaseSandboxScope frees the host's in-memory state for a namespace a Solo
// sandbox owns once its row is gone. Workflow run namespaces belong to the
// engine and are never released here.
func (s *SandboxService) releaseSandboxScope(purpose models.SandboxPurpose, runID, reason string) {
	if s.host == nil || runID == "" || purpose != models.SandboxPurposeSolo {
		return
	}
	s.host.ReleaseRun(runID, reason)
}
