// Package engine implements the finite-state-machine orchestrator: nodes
// are states, edges are transitions (success / failure / rollback). It
// drives node executors, evaluates guards, persists per-node StateRuns and
// the run-level state trace, and on failure can roll back to a checkpoint
// (restoring the variable snapshot and injecting error context).
package engine

import (
	"sync"
	"sync/atomic"
	"time"

	previewapi "github.com/cocofhu/grasp/internal/preview/api"

	runmodule "github.com/cocofhu/grasp/internal/run"

	agentapi "github.com/cocofhu/grasp/internal/agentcatalog/api"

	auditapi "github.com/cocofhu/grasp/internal/audit/api"
	"github.com/cocofhu/grasp/internal/blob"
	"github.com/cocofhu/grasp/internal/chatsession"
	workflowapiport "github.com/cocofhu/grasp/internal/engine/api"
	"github.com/cocofhu/grasp/internal/lang"
	"github.com/cocofhu/grasp/internal/mcp"
	modelconfigapi "github.com/cocofhu/grasp/internal/modelconfig/api"
	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/pagebridge"
	projectapi "github.com/cocofhu/grasp/internal/project/api"
	"github.com/cocofhu/grasp/internal/prompts"
	"github.com/cocofhu/grasp/internal/runtime"
	shareapi "github.com/cocofhu/grasp/internal/share/api"
	"github.com/cocofhu/grasp/internal/shutdown"
	ledgerapi "github.com/cocofhu/grasp/internal/tokenledger/api"
	workflowapi "github.com/cocofhu/grasp/internal/workflow/api"

	"gorm.io/gorm"
)

type workflowLaunchCatalog interface {
	Head(id string) (workflowapi.Definition, error)
	Version(id string, version int) (workflowapi.Version, error)
	workflowapi.LastRunRecorder
}

// Engine orchestrates workflow runs.
type Engine struct {
	Sessions            workflowapiport.Sessions
	SessionRecords      SessionRunRecords
	SessionRunsEnabled  func() bool
	modelConfigurations modelconfigapi.ConfigurationReader
	projects            projectapi.Lookup
	workflows           workflowLaunchCatalog
	db                  *gorm.DB
	provider            runtime.ExecProvider
	host                *mcp.Host
	store               mcp.Store
	ledger              ledgerapi.Writer
	broker              *Broker
	// sem bounds the number of runs actively executing (in the "running"
	// state). Its capacity follows the effective max_sandboxes and can be
	// changed at runtime via SetMaxConcurrent (settings page).
	sem *sema
	// wake coalesces signals to drain the queued-run backlog.
	wake           chan struct{}
	stop           chan struct{}
	lifecycleMu    sync.Mutex
	started        bool
	stopped        bool
	visitorTickers shutdown.Tickers

	// deferredSessions briefly backs off runs waiting for session capacity.
	// The queue and visit cursor remain durable in the run record.
	admissionMu      sync.Mutex
	deferredSessions map[string]time.Time

	// autoRetryMax caps how many times a node that fails with retryable=true
	// (and has no explicit failure/rollback edge) is auto-retried from the
	// failure position before the run is failed. 0 disables auto-retry.
	// Live-tunable from the settings page via SetAutoRetryMax; the raw engine
	// defaults to disabled so tests that don't wire settings keep the old
	// fail-fast behavior (production enables it via SettingsService.ApplyOnBoot,
	// whose config default is 3). Stored as Int64 to avoid int→int32 narrowing
	// (CodeQL #7); only negative inputs are clamped to 0.
	autoRetryMax atomic.Int64

	// resumeMu guards resumeLocks; resumeLocks serializes human-resume
	// operations (gate resume / react reply) per "runID:nodeID" so a
	// double-submit (e.g. a page refresh re-enabling the confirm button while
	// the first reply is still being processed by the slow sandbox agent)
	// cannot both pass the "already done" guard and advance the FSM twice.
	// liveMu serializes Live session state transitions.
	liveMu sync.Mutex

	resumeMu    sync.Mutex
	resumeLocks map[string]*sync.Mutex

	// execMu guards execRuns / execGen. execRuns is the set of runs that
	// currently have a live execute() goroutine. The FSM keeps exactly one
	// active node per run, so a run must be driven by at most one goroutine.
	// execGen is a per-run ownership token: Cancel/ResumeFrom may force-clear a
	// zombie slot (agent still blocked in RunAgent after the run was cancelled)
	// by bumping the generation so the late driver's deferred endExecute cannot
	// delete a newer driver's claim.
	execMu   sync.Mutex
	execRuns map[string]bool
	execGen  map[string]uint64
	// autoMu guards autoRuns: the in-flight auto Agent calls a user takeover
	// may cancel (see takeover.go). Lazily initialised.
	autoMu   sync.Mutex
	autoRuns map[string]*autoRun
	// act debounces Run.last_activity_at writes (see touchActivity).
	activityOnce sync.Once
	act          *activityTracker

	// haltMu guards halted: when true the dispatcher stops admitting work and
	// running drivers requeue their run at the next node boundary.
	haltMu sync.RWMutex
	halted bool

	// reattachMu guards pendingReattach / adoptedSandboxes: agent nodes found
	// mid-flight on startup whose sandbox is still alive. Their slots are
	// reserved in New; ResumeInterrupted starts their drivers once the
	// composition root has wired the sandbox registry.
	reattachMu       sync.Mutex
	pendingReattach  []reattachInfo
	adoptedSandboxes map[string]bool

	// defaultVarsLookup, when set, returns a workflow's default variables so
	// StartRun can seed them into vars.* before Graph.Variables and launch
	// inputs overlay. Optional (nil = no default seed).
	defaultVarsLookup func(workflowID string) []models.WorkspaceVariable

	// auditRecorder, when set, receives lifecycle events
	// (run terminal states, gate decisions). Fail-open is the recorder's job.
	auditRecorder func(rec auditapi.Record)

	issues previewapi.GateFeedback

	liveSessions previewapi.Sessions

	// failures aggregates run_error.json for a failed run. Optional in tests
	// (nil falls back to a short-lived RunService on e.db).
	failures RunFailureAggregator

	// shareRevoker invalidates unused GateShareLinks when a gate/run ends.
	shareRevoker shareapi.Revocations

	// reviewSess holds per parked producer session FIFO + single worker for
	// node-inline review, gate hot-revise and visitor lanes.
	reviewSess chatsession.Registry[*reviewSession] // key: laneSessionKey
	// pendingTurns stores the node's own dialogue FIFOs for restart recovery.
	pendingTurns *chatsession.PendingStore

	// dialogues is the per node versioned dialogue state (lazy).
	dialogueOnce sync.Once
	dialogues    *dialogueHub

	// visitorMu guards visitorLanes: share-link visitor lanes holding (or
	// about to hold) a sandbox chat, for the per-link cap and idle sweep.
	visitorMu    sync.Mutex
	visitorLanes map[string]*visitorLaneState // key: runID|producerID|lane
	visitorSweep sync.Once

	// pageMu guards pageSessions: the page_* session id of each running turn
	// whose sender is on a direct preview with page control open.
	pageMu       sync.Mutex
	pageSessions map[string]*pageSession

	// pageHub is the direct-preview connection table. A turn mints a page
	// session only when this sender's status is online. Nil in tests that
	// never drive a page.
	pageHub *pagebridge.Hub

	// skills looks up Agents for the agent_profile runtime gate.
	skills SkillLookup

	// blobs externalizes PromptImage bytes (optional in unit tests).
	blobs blob.Store

	// refs pins and renders @ references on workflow turns (optional).
	refs ReferencePinner
}

// SetBlobStore wires attachment externalization for StartRun / react turns.
func (e *Engine) SetBlobStore(store blob.Store) { e.blobs = store }

// ReferencePinner fixes @ reference snapshots when a workflow turn begins and
// renders them for the prompt. The composition root injects the Solo session service.
type ReferencePinner interface {
	PinRunReferences(runID, nodeID, userID string, refs []models.MessageReference) []models.MessageReference
	RenderReferenceBlock(l lang.Tag, refs []models.MessageReference) string
}

// SetReferencePinner wires @ references for workflow turns. Without one,
// references are kept on the turn but not rendered into the prompt.
func (e *Engine) SetReferencePinner(p ReferencePinner) { e.refs = p }

// SetPageHub wires the direct-preview hub consulted before a turn mints a
// page session. Online means the sender is on that preview and has opened
// page control.
func (e *Engine) SetPageHub(h *pagebridge.Hub) { e.pageHub = h }

// New creates the engine and its scheduling state for Start.
func New(db *gorm.DB, provider runtime.ExecProvider, host *mcp.Host, store mcp.Store, maxRuns int, ledger ledgerapi.Writer, modelConfigurations modelconfigapi.ConfigurationReader, projects projectapi.Lookup, workflows workflowLaunchCatalog, liveSessions previewapi.Sessions, issues previewapi.GateFeedback) *Engine {
	return &Engine{
		db: db, provider: provider, host: host, store: store, ledger: ledger,
		modelConfigurations: modelConfigurations,
		projects:            projects,
		workflows:           workflows,
		liveSessions:        liveSessions,
		issues:              issues,
		broker:              NewBroker(), sem: newSema(maxRuns),
		wake: make(chan struct{}, 1), stop: make(chan struct{}),
		resumeLocks: map[string]*sync.Mutex{},
		execRuns:    map[string]bool{}, execGen: map[string]uint64{},
		adoptedSandboxes: map[string]bool{},
		pendingTurns:     chatsession.NewPendingStore(db),
	}
}

// Start reconciles interrupted Runs before dispatching the queued backlog.
func (e *Engine) Start() {
	e.lifecycleMu.Lock()
	defer e.lifecycleMu.Unlock()
	if e.started || e.stopped {
		return
	}
	e.started = true
	e.visitorTickers.Start()
	if sink, ok := e.provider.(interface {
		SetEventSink(func(runID, nodeID string, events []models.AcpEvent, busy bool))
	}); ok {
		sink.SetEventSink(e.publishAcp)
	}
	if sink, ok := e.provider.(interface {
		SetBridgeLiveSink(func(runID, nodeID, lane string))
	}); ok {
		sink.SetBridgeLiveSink(e.sandboxBridgeLive)
	}

	e.attachHost()
	// Reconcile before the dispatcher starts so adopted runs reserve their
	// slots ahead of the queued backlog.
	e.reconcileInterrupted()

	go e.dispatch()
}

// attachHost registers the engine as the owner of workflow run namespaces on
// the artifact MCP host, plus its artifact write hooks.
func (e *Engine) attachHost() {
	e.host.AddScopeSource(e.runScope)
	e.host.SetDownstreamSource(e.runDownstream)
	e.host.SetAfterWriteArtifact(e.syncAfterPrimaryArtifactWrite)
	e.host.SetArtifactPreviewHook(e.setReactPreviewArtifact)
}

// SetMaxConcurrent changes the live cap on simultaneously executing runs and
// nudges the dispatcher so a raised limit immediately admits more queued runs.
func (e *Engine) SetMaxConcurrent(n int) {
	e.sem.SetLimit(n)
	e.signalDispatch()
}

// SkillLookup reads the saved Agent profiles referenced by workflow nodes.
type SkillLookup interface {
	Get(name string) (agentapi.Agent, bool)
}

// SetAgents wires the Agent catalog used by the agent_profile gate.
func (e *Engine) SetAgents(skills SkillLookup) { e.skills = skills }

// SetDefaultVarsLookup wires the lookup used by StartRun to seed a workflow's
// default variables into the run's vars.* namespace.
func (e *Engine) SetDefaultVarsLookup(fn func(workflowID string) []models.WorkspaceVariable) {
	e.defaultVarsLookup = fn
}

// SetShareRevoker wires GateShareLink invalidation on resume/cancel/finish.
func (e *Engine) SetShareRevoker(r shareapi.Revocations) {
	e.shareRevoker = r
}

// SetAuditRecorder wires audit recording for run lifecycle / gate events.
func (e *Engine) SetAuditRecorder(fn func(rec auditapi.Record)) {
	e.auditRecorder = fn
}

func (e *Engine) recordAudit(rec auditapi.Record) {
	if e == nil || e.auditRecorder == nil {
		return
	}
	e.auditRecorder(rec)
}

// RunFailureAggregator is the narrow failure-report port used when a run ends
// failed. Composition root injects *services.RunService.
type RunFailureAggregator interface {
	AggregateRunFailure(runID string, degradeNote prompts.Key) runmodule.RunFailureInfo
}

// SetRunFailureAggregator wires the run_error.json aggregation used on finish.
func (e *Engine) SetRunFailureAggregator(a RunFailureAggregator) {
	e.failures = a
}

func (e *Engine) runFailures() RunFailureAggregator {
	if e.failures != nil {
		return e.failures
	}
	return runmodule.New(e.db)
}

// SetAutoRetryMax changes the live cap on how many times a failed node is
// auto-retried from its failure position (see autoRetryMax). Negative clamps to
// 0 (disabled). Non-negative values are stored as int64 with no MaxInt32 product
// clamp (CodeQL #7). Driven by the settings page / config.
func (e *Engine) SetAutoRetryMax(n int) {
	if n < 0 {
		n = 0
	}
	e.autoRetryMax.Store(int64(n))
}

// AutoRetryMax returns the current per-node auto-retry cap (0 = disabled).
func (e *Engine) AutoRetryMax() int { return int(e.autoRetryMax.Load()) }
