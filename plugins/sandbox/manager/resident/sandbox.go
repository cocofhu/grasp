package resident

import (
	"context"
	"os"
	"sync"
	"sync/atomic"
	"time"

	"gorm.io/gorm"

	"github.com/cocofhu/grasp/plugins/agent/api/grants"
	agentapi "github.com/cocofhu/grasp/plugins/agent/catalog/api"
	"github.com/cocofhu/grasp/plugins/agent/credentials/api/envauth"
	"github.com/cocofhu/grasp/plugins/agent/modelconfig/api/modelrouting"
	conversationapi "github.com/cocofhu/grasp/plugins/conversation/records/api"
	installationapi "github.com/cocofhu/grasp/plugins/identity/installation/api"
	captureapi "github.com/cocofhu/grasp/plugins/projects/workspaces/api/changes/capture"
	"github.com/cocofhu/grasp/plugins/projects/workspaces/api/worktree"
	"github.com/cocofhu/grasp/plugins/sandbox/gateway"
	sandboxops "github.com/cocofhu/grasp/plugins/sandbox/manager"
	"github.com/cocofhu/grasp/plugins/sandbox/manager/monitor"
	"github.com/cocofhu/grasp/plugins/sandbox/records/api/sandboxstate"
	"github.com/cocofhu/grasp/plugins/sandbox/settings"
	"github.com/cocofhu/grasp/plugins/storage/objectstore"
	"github.com/cocofhu/grasp/plugins/usage/api/usageinput"
)

type sessionScope interface {
	PlatformTools(*grants.AgentCapabilities) []map[string]any
	SetActiveSession(sessionID string, capabilities *grants.AgentCapabilities)
	ReleaseSession(sessionID, reason string)
}

// Service owns admission, activity, recovery and cleanup for project environments.
// Backend differences are hidden behind the manager; capacity and idle policy are shared.
type Service struct {
	legacyProjectWriters    bool
	projectActive           func(context.Context, string, string) bool
	metrics                 *monitor.Monitor
	chatLogins              *sandboxops.CodexResidents
	projectStarts           sync.Map
	chatLocks               sync.Map
	sessions                conversationapi.ProjectSessions
	policy                  installationapi.CapacityPolicy
	chats                   map[string]*sessionBridge
	validateWorkspace       func(context.Context, string, string, worktree.Validator) error
	db                      *gorm.DB
	mgr                     *gateway.Manager
	skills                  agentapi.RuntimeProfiles
	tools                   sessionScope
	removeResident          func(context.Context, uint) error
	reclaimWithGuest        func(context.Context, sandboxops.ReclaimTarget, bool) error
	finishSavedGuestRelease func(context.Context, sandboxops.ReclaimRelease) error
	resumeGuest             func(context.Context, sandboxops.ResumeTarget, func() (gateway.Spec, error)) (*gateway.Sandbox, bool, error)
	usage                   usageinput.Reporter
	mcpEndpoint             settings.Endpoint
	env                     map[string]string
	credentialReferences    func() map[string]string
	modelBinding            func(string, *modelrouting.AgentBinding) (modelrouting.Resolved, error)
	selectedCredential      envauth.SelectedCredentialFunc
	gitCredential           envauth.GitCredentialFunc
	repository              envauth.RepositoryLookup
	// Atomic tunables are read from lifecycle and admission paths under different locks.
	idleTTL          atomic.Int64
	max              atomic.Int64
	capacityMu       sync.Mutex
	admission        sandboxAdmission
	backups          objectstore.Store
	archives         residentRecoveryArchives
	sweepRecovery    func(context.Context)
	idleSweep        idleSweeper
	startup          startupReconciler
	changes          captureapi.Resident
	backupKeep       atomic.Int64
	conversationBusy func(uint) bool
	// conversationOnDestroy updates all conversations when their shared sandbox is removed.
	conversationOnDestroy   func(sandboxID uint)
	conversationOnRecovered func(sandboxID uint)
	// conversationOnPaused reports a running resident the provider paused.
	conversationOnPaused func(sandboxID uint)

	mu sync.Mutex
	// Per-resident locks serialize recovery with explicit destruction without
	// making one unavailable sandbox block every other session.
	sandboxRecoveryLocks sync.Map
	// modelActive tracks model turns concurrent with an idle-reclamation probe.
	modelActive map[uint]time.Time
	// projectUses protects Git and setup operations without holding the
	// recovery mutex across long guest commands.
	projectUses map[uint]int
	// externalSessions counts open user connections (SSH gateway) per sandbox;
	// externalEnded records the final disconnect on services without a lease store.
	externalSessions map[uint]int
	externalEnded    map[uint]time.Time
	memoryTrims      map[uint]*memoryTrimState
	memoryTrim       MemoryTrimPolicy
	// recoveryKinds caches each sandbox's gateway recovery kind for the sweeper.
	recoveryKinds map[uint]sandboxstate.SandboxRecoveryKind
	// conversationBridgeReady defaults to sandbox.WaitForACPReady; tests replace it.
	conversationBridgeReady func(context.Context, *gateway.Sandbox) error
}

// Options configures the service.
type Options struct {
	ModelBinding func(string, *modelrouting.AgentBinding) (modelrouting.Resolved, error)
	MCPEndpoint  settings.Endpoint
	// Env is the vendor-neutral sandbox env (e.g. CURSOR_API_KEY for the
	// reference image), injected into Conversation sandboxes.
	Env     map[string]string
	IdleTTL time.Duration
	Max     int
	// BridgeReady may provide the bridge readiness probe used during recovery.
	BridgeReady func(context.Context, *gateway.Sandbox) error
	// MemoryTrim returns idle E2B guests' page cache to the host pool.
	MemoryTrim MemoryTrimPolicy
	// CredentialReferences resolves ${credential:<id>} values for MCP
	// templates without placing those values in the process environment.
	CredentialReferences func() map[string]string
	// SelectedCredential resolves an explicitly selected extra environment credential.
	// A missing id returns ok=false and must not fall back to another row.
	SelectedCredential envauth.SelectedCredentialFunc
	// GitCredential resolves the secret and host of a repository's credential.
	GitCredential envauth.GitCredentialFunc
	// Repository reads a repository's current commit author and credential ID.
	Repository envauth.RepositoryLookup
}

func newSandboxState(db *gorm.DB, mgr *gateway.Manager, skills agentapi.RuntimeProfiles, opts Options, usage usageinput.Reporter) *Service {
	if opts.IdleTTL <= 0 {
		opts.IdleTTL = 6 * time.Hour
	}
	if opts.Max <= 0 {
		opts.Max = 15
	}
	s := &Service{
		legacyProjectWriters: os.Getenv("GRASP_ROLLOUT_SOURCE_TABLES") == "46",

		db: db, mgr: mgr, skills: skills, usage: usage,
		mcpEndpoint:             opts.MCPEndpoint,
		env:                     opts.Env,
		credentialReferences:    opts.CredentialReferences,
		modelBinding:            opts.ModelBinding,
		conversationBridgeReady: opts.BridgeReady,
		selectedCredential:      opts.SelectedCredential,
		gitCredential:           opts.GitCredential,
		repository:              opts.Repository,
		modelActive:             map[uint]time.Time{},
		memoryTrims:             map[uint]*memoryTrimState{},
		memoryTrim:              opts.MemoryTrim,
		recoveryKinds:           map[uint]sandboxstate.SandboxRecoveryKind{},
	}
	s.idleTTL.Store(int64(opts.IdleTTL))
	s.max.Store(int64(opts.Max))
	s.backupKeep.Store(1)
	return s
}

// IdleTTL and MaxSandboxes expose the shared live policy.
func (s *Service) IdleTTL() time.Duration { return time.Duration(s.idleTTL.Load()) }
func (s *Service) MaxSandboxes() int      { return int(s.max.Load()) }

// Manager exposes the underlying sandbox manager for probes and data-plane access.
func (s *Service) Manager() *gateway.Manager { return s.mgr }

// ApplySandboxLimits updates both admission and the defaults for subsequent guest requests.
func (s *Service) ApplySandboxLimits(limits installationapi.SandboxLimits) {
	s.SetIdleTTL(limits.IdleTTL)
	s.SetMaxSandboxes(limits.MaxSandboxes)
	gateway.SetDefaultMemoryMB(limits.MemoryMB)
	gateway.SetAgentIdleTimeout(limits.AgentIdleTimeout)
}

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
