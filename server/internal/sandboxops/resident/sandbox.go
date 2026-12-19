package resident

import (
	"context"
	"sync"
	"sync/atomic"
	"time"

	"github.com/cocofhu/grasp/internal/agentcatalog"
	agentapi "github.com/cocofhu/grasp/internal/agentcatalog/api"
	soloapi "github.com/cocofhu/grasp/internal/solo/api"

	"github.com/cocofhu/grasp/internal/envauth"
	"github.com/cocofhu/grasp/internal/lang"
	"github.com/cocofhu/grasp/internal/modelrouting"
	"github.com/cocofhu/grasp/internal/models"
	sandboxapi "github.com/cocofhu/grasp/internal/sandbox/api"
	sandbox "github.com/cocofhu/grasp/internal/sandboxgw"
	"github.com/cocofhu/grasp/internal/sandboxops"
	"github.com/cocofhu/grasp/internal/solobackup"
	ledgerapi "github.com/cocofhu/grasp/internal/tokenledger/api"
	"github.com/cocofhu/grasp/internal/workspacechanges"

	"gorm.io/gorm"
)

type sessionScope interface {
	SetActiveSession(sessionID string, capabilities *models.AgentCapabilities, language lang.Tag)
	ReleaseSession(sessionID, reason string)
	TakePendingQuestions(sessionID string) []models.ReactQuestion
	TakePendingForms(sessionID string) []models.ReactForm
}

// Service owns admission, activity, recovery and cleanup for project environments.
// Backend differences are hidden behind the manager; capacity and idle policy are shared.
type Service struct {
	chatLogins              *sandboxops.CodexResidents
	projectStarts           sync.Map
	chatLocks               sync.Map
	sessions                soloapi.ProjectSessions
	chats                   map[string]*sessionBridge
	validateWorkspace       func(context.Context, string, string, *sandbox.Sandbox) error
	db                      *gorm.DB
	mgr                     *sandbox.Manager
	skills                  *agentcatalog.Service
	tools                   sessionScope
	removeResident          func(context.Context, uint) error
	reclaimWithGuest        func(context.Context, sandboxapi.ReclaimTarget, bool) error
	finishSavedGuestRelease func(context.Context, sandboxapi.ReclaimRelease, func(context.Context) error) error
	resumeGuest             func(context.Context, sandboxapi.ResumeTarget, func() (sandbox.Spec, error)) (*sandbox.Sandbox, bool, error)
	ledger                  ledgerapi.Writer
	// shared provides workspace files, MCP servers and ordinary environment defaults.
	shared *agentcatalog.Shared

	mcpEndpoint          string
	env                  map[string]string
	credentialReferences func() map[string]string
	modelBinding         func(string, *modelrouting.Binding) (modelrouting.Resolved, error)
	selectedCredential   envauth.SelectedCredentialFunc
	gitCredential        envauth.GitCredentialFunc
	repository           func(id string) (name, email, credentialID string, ok bool)
	// Atomic tunables are read from lifecycle and admission paths under different locks.
	idleTTL          atomic.Int64
	max              atomic.Int64
	capacityMu       sync.Mutex
	admission        sandboxAdmission
	backups          solobackup.Store
	archives         residentRecoveryArchives
	sweepRecovery    func(context.Context)
	idleSweep        idleSweeper
	startup          startupReconciler
	changes          workspacechanges.BindCapture
	workspaceCapture workspaceCapture
	backupKeep       atomic.Int64
	soloBusy         func(uint) bool
	// soloOnDestroy updates all conversations when their shared sandbox is removed.
	soloOnDestroy   func(sandboxID uint)
	soloOnRecovered func(sandboxID uint)
	// soloOnPaused reports a running resident the provider paused.
	soloOnPaused func(sandboxID uint)

	mu sync.Mutex
	// Per-resident locks serialize recovery with explicit destruction without
	// making one unavailable sandbox block every other session.
	soloRecoveryLocks sync.Map
	// modelActive tracks model turns concurrent with an idle-reclamation probe.
	modelActive map[uint]time.Time
	// projectUses protects Git and setup operations without holding the
	// recovery mutex across long guest commands.
	projectUses map[uint]int
	// externalSessions counts open user connections (SSH gateway) per sandbox;
	// externalEnded is when the last one closed and restarts the idle interval.
	externalSessions map[uint]int
	externalEnded    map[uint]time.Time
	memoryTrims      map[uint]*memoryTrimState
	memoryTrim       MemoryTrimPolicy
	// recoveryKinds caches each sandbox's gateway recovery kind for the sweeper.
	recoveryKinds map[uint]models.SandboxRecoveryKind
	// soloBridgeReady defaults to sandbox.WaitForACPReady; tests replace it.
	soloBridgeReady func(context.Context, *sandbox.Sandbox) error
}

// Options configures the service.
type Options struct {
	ModelBinding func(string, *modelrouting.Binding) (modelrouting.Resolved, error)
	MCPEndpoint  string
	// Env is the vendor-neutral sandbox env (e.g. CURSOR_API_KEY for the
	// reference image), injected into Solo sandboxes.
	Env     map[string]string
	IdleTTL time.Duration
	Max     int
	// BridgeReady may provide the bridge readiness probe used during recovery.
	BridgeReady func(context.Context, *sandbox.Sandbox) error
	// MemoryTrim returns idle E2B guests' page cache to the host pool.
	MemoryTrim MemoryTrimPolicy
	// SharedAgent optional baseline used by Open / OpenAgentSandbox.
	SharedAgent *agentcatalog.Shared
	// CredentialReferences resolves ${credential:<id>} values for MCP
	// templates without placing those values in the process environment.
	CredentialReferences func() map[string]string
	// SelectedCredential resolves an explicitly selected extra environment credential.
	// A missing id returns ok=false and must not fall back to another row.
	SelectedCredential envauth.SelectedCredentialFunc
	// GitCredential resolves the secret and host of a repository's credential.
	GitCredential envauth.GitCredentialFunc
	// Repository reads a repository's current commit author and credential ID.
	Repository func(id string) (name, email, credentialID string, ok bool)
}

func newSandboxState(db *gorm.DB, mgr *sandbox.Manager, skills *agentcatalog.Service, opts Options, ledger ledgerapi.Writer) *Service {
	if opts.IdleTTL <= 0 {
		opts.IdleTTL = 6 * time.Hour
	}
	if opts.Max <= 0 {
		opts.Max = 15
	}
	s := &Service{
		db: db, mgr: mgr, skills: skills, ledger: ledger,
		shared:               opts.SharedAgent,
		mcpEndpoint:          opts.MCPEndpoint,
		env:                  opts.Env,
		credentialReferences: opts.CredentialReferences,
		modelBinding:         opts.ModelBinding,
		soloBridgeReady:      opts.BridgeReady,
		selectedCredential:   opts.SelectedCredential,
		gitCredential:        opts.GitCredential,
		repository:           opts.Repository,
		modelActive:          map[uint]time.Time{},
		memoryTrims:          map[uint]*memoryTrimState{},
		memoryTrim:           opts.MemoryTrim,
		recoveryKinds:        map[uint]models.SandboxRecoveryKind{},
	}
	s.idleTTL.Store(int64(opts.IdleTTL))
	s.max.Store(int64(opts.Max))
	s.backupKeep.Store(1)
	return s
}

// SetSharedAgent wires the shared workspace files and ordinary defaults.
func (s *Service) SetSharedAgent(shared *agentcatalog.Shared) {
	if s == nil {
		return
	}
	s.shared = shared
}

// effectiveAgent merges shared workspace defaults without granting authorization.
func (s *Service) effectiveAgent(agent agentapi.Agent) agentapi.Agent {
	if s == nil || s.shared == nil {
		return agentcatalog.ExtendOverlay(agentapi.SharedAgentConfig{}, agent)
	}
	return agentcatalog.ExtendOverlay(s.shared.Get(), agent)
}

// IdleTTL and MaxSandboxes expose the shared live policy.
func (s *Service) IdleTTL() time.Duration { return time.Duration(s.idleTTL.Load()) }
func (s *Service) MaxSandboxes() int      { return int(s.max.Load()) }

// Manager exposes the underlying sandbox manager for probes and data-plane access.
func (s *Service) Manager() *sandbox.Manager { return s.mgr }

func (s *Service) SetIdleTTL(ttl time.Duration) {
	if ttl > 0 {
		s.idleTTL.Store(int64(ttl))
	}
}

func (s *Service) SetMaxSandboxes(n int) {
	if n > 0 {
		s.max.Store(int64(n))
	}
}
