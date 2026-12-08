package services

import (
	"context"
	"sync"
	"sync/atomic"
	"time"

	"github.com/cocofhu/grasp/internal/agentcatalog"
	agentapi "github.com/cocofhu/grasp/internal/agentcatalog/api"

	"github.com/cocofhu/grasp/internal/envauth"
	"github.com/cocofhu/grasp/internal/lang"
	"github.com/cocofhu/grasp/internal/modelrouting"
	"github.com/cocofhu/grasp/internal/models"
	sandboxapi "github.com/cocofhu/grasp/internal/sandbox/api"
	sandbox "github.com/cocofhu/grasp/internal/sandboxgw"
	"github.com/cocofhu/grasp/internal/solobackup"
	ledgerapi "github.com/cocofhu/grasp/internal/tokenledger/api"
	"github.com/cocofhu/grasp/internal/workspacechanges"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

func randID() string { return uuid.NewString()[:8] }

type soloSandboxScope interface {
	ActivateSolo(runID string, capabilities *models.AgentCapabilities, language lang.Tag)
	ReleaseSolo(purpose models.SandboxPurpose, runID, reason string)
	TakeSoloAsks(runID string) ([]models.ReactQuestion, []models.ReactForm)
}

type codexResidentOps interface {
	Install(backend modelrouting.Backend, home, body string, env map[string]string) (credentialID, version string, err error)
	RegisterApplied(id uint, sb *sandbox.Sandbox, credentialID string, backend modelrouting.Backend, configRoot, version string)
	AfterAttach(id uint, sb *sandbox.Sandbox, backend modelrouting.Backend, configRoot string, binding *modelrouting.Binding, resolve func(string, *modelrouting.Binding) (modelrouting.Resolved, error))
	Turn(ctx context.Context, id uint, send func() (*sandbox.ChatResult, error)) (*sandbox.ChatResult, error)
	Forget(id uint)
}

// SandboxService owns admission, activity, recovery and cleanup for all sandbox purposes.
// Backend differences are hidden behind the manager; capacity and idle policy are shared.
type SandboxService struct {
	db                      *gorm.DB
	mgr                     *sandbox.Manager
	skills                  *agentcatalog.Service
	soloScope               soloSandboxScope
	launcher                agentLauncher
	removeResident          func(context.Context, uint) error
	reclaimWithGuest        func(context.Context, sandboxapi.ReclaimTarget, bool) error
	finishSavedGuestRelease func(context.Context, sandboxapi.ReclaimRelease, func(context.Context) error) error
	resumeGuest             func(context.Context, sandboxapi.ResumeTarget, func() (sandbox.Spec, error)) (*sandbox.Sandbox, bool, error)
	ledger                  ledgerapi.Writer
	// shared provides workspace files, MCP servers and ordinary environment defaults.
	shared *agentcatalog.Shared

	profilesRoot         string
	mcpEndpoint          string
	env                  map[string]string
	credentialReferences func() map[string]string
	modelBinding         func(string, *modelrouting.Binding) (modelrouting.Resolved, error)
	selectedCredential   envauth.SelectedCredentialFunc
	gitCredential        envauth.GitCredentialFunc
	project              func(id string) (name, email, credentialID string, ok bool)
	// Atomic tunables are read from lifecycle and admission paths under different locks.
	idleTTL          atomic.Int64
	max              atomic.Int64
	capacityMu       sync.Mutex
	admission        sandboxAdmission
	backups          solobackup.Store
	archives         residentRecoveryArchives
	agentLanguage    func(sandboxapi.AgentLanguageScope) lang.Tag
	sweepRecovery    func(context.Context)
	idleSweep        idleSweeper
	startup          startupReconciler
	changes          workspacechanges.BindCapture
	workspaceCapture workspaceCapture
	backupKeep       atomic.Int64
	soloBusy         func(uint) bool
	// soloOnDestroy tells the Solo service a purpose=solo sandbox is gone.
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
	// externalSessions counts open user connections (SSH gateway) per sandbox;
	// externalEnded is when the last one closed and restarts the idle interval.
	externalSessions map[uint]int
	externalEnded    map[uint]time.Time
	// sshAdmin reports accounts the SSH gateway lets into any sandbox.
	sshAdmin    func(string) bool
	memoryTrims map[uint]*memoryTrimState
	memoryTrim  MemoryTrimPolicy
	// recoveryKinds caches each sandbox's gateway recovery kind for the sweeper.
	recoveryKinds map[uint]models.SandboxRecoveryKind
	live          map[uint]*liveSandbox
	// runActive marks per-run node sandboxes (by container name) that are
	// currently executing. These are owned by the runtime provider, not by
	// this service's ACP pool; the flag protects them from being stopped or
	// swept while in use.
	runActive           map[string]bool
	runTasks            map[string]int
	runResidents        runResidents
	runRecoveryPreparer runRecoveryPreparation
	// codex keeps the resident copy aligned with the platform login.
	codex codexResidentOps
	// soloRouteRuntime defaults to the real manager and ACP bridge. Tests can
	// supply the same operations without requiring Docker or SSH.
	soloRouteRuntime soloRouteOps
	soloResident     soloResidentPorts
	// soloBridgeReady defaults to sandbox.WaitForACPReady; tests replace it.
	soloBridgeReady func(context.Context, *sandbox.Sandbox) error
}

// liveSandbox is the in-memory connection state for a running sandbox.
type liveSandbox struct {
	modelBindingFingerprint string
	gitBindingsFingerprint  string
	sb                      *sandbox.Sandbox
	acp                     *sandbox.ACPClient
	home                    string
	prepared                *sandboxapi.PreparedLaunch
	// soloRouteAgent identifies the applied route between re-prime completion
	// and Solo's persistence write. It never changes the saved Agent profile.
	soloRouteAgent *agentapi.Agent
	switching      bool
	busy           bool
}

// SandboxOptions configures the service.
type SandboxOptions struct {
	ModelBinding func(string, *modelrouting.Binding) (modelrouting.Resolved, error)
	ProfilesRoot string
	MCPEndpoint  string
	// Env is the vendor-neutral sandbox env (e.g. CURSOR_API_KEY for the
	// reference image), injected into Solo sandboxes.
	Env     map[string]string
	IdleTTL time.Duration
	Max     int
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
	// Project reads a repository's current commit author and credential ID.
	Project func(id string) (name, email, credentialID string, ok bool)
}

// SandboxView is the API shape: the persisted record plus live-derived flags.
type SandboxView struct {
	sandboxapi.Resident
	ContainerStatus models.SandboxObservationStatus `json:"containerStatus"`
	Busy            bool                            `json:"busy"`
	Connected       bool                            `json:"connected"`
	HasCodeServer   bool                            `json:"hasCodeServer"`
	HasACP          bool                            `json:"hasAcp"`
	// Password is the sandbox Token also injected as ROOT_PASSWORD /
	// ACP_BRIDGE_PASSWORD. Exposed so operators can log into
	// code-server / ACP when opening the published host:port directly
	// (remote-dev Environment.password parity). Empty when unset.
	Password string `json:"password,omitempty"`
	// Endpoints are user-visible host:port addresses. GetView only returns
	// session/ide/ssh; CDP/noVNC (9222/6080) are internal and never included.
	// List leaves this nil so JSON omits the field.
	Endpoints         map[string]string `json:"endpoints,omitempty"`
	EndpointTransport string            `json:"endpointTransport,omitempty"`
}

func newSandboxState(db *gorm.DB, mgr *sandbox.Manager, skills *agentcatalog.Service, opts SandboxOptions, ledger ledgerapi.Writer) *SandboxService {
	if opts.IdleTTL <= 0 {
		opts.IdleTTL = 6 * time.Hour
	}
	if opts.Max <= 0 {
		opts.Max = 15
	}
	s := &SandboxService{
		db: db, mgr: mgr, skills: skills, ledger: ledger,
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
	return s
}

// SetSharedAgent wires the shared workspace files and ordinary defaults.
func (s *SandboxService) SetSharedAgent(shared *agentcatalog.Shared) {
	if s == nil {
		return
	}
	s.shared = shared
}

// effectiveAgent merges shared workspace defaults without granting authorization.
func (s *SandboxService) effectiveAgent(agent agentapi.Agent) agentapi.Agent {
	if s == nil || s.shared == nil {
		return agentcatalog.ExtendOverlay(agentapi.SharedAgentConfig{}, agent)
	}
	return agentcatalog.ExtendOverlay(s.shared.Get(), agent)
}

// IdleTTL and MaxSandboxes expose the shared live policy.
func (s *SandboxService) IdleTTL() time.Duration { return time.Duration(s.idleTTL.Load()) }
func (s *SandboxService) MaxSandboxes() int      { return int(s.max.Load()) }

// Manager exposes the underlying sandbox manager for probes and data-plane access.
func (s *SandboxService) Manager() *sandbox.Manager { return s.mgr }

func (s *SandboxService) SetIdleTTL(ttl time.Duration) {
	if ttl > 0 {
		s.idleTTL.Store(int64(ttl))
	}
}

func (s *SandboxService) SetMaxSandboxes(n int) {
	if n > 0 {
		s.max.Store(int64(n))
	}
}
