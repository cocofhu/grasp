// Package engine schedules workflow runs and drives durable session transitions.
package engine

import (
	"sync"
	"sync/atomic"
	"time"

	runmodule "github.com/cocofhu/grasp/internal/run"

	agentapi "github.com/cocofhu/grasp/internal/agentcatalog/api"

	auditapi "github.com/cocofhu/grasp/internal/audit/api"
	"github.com/cocofhu/grasp/internal/blob"
	workflowapiport "github.com/cocofhu/grasp/internal/engine/api"
	"github.com/cocofhu/grasp/internal/mcp"
	modelconfigapi "github.com/cocofhu/grasp/internal/modelconfig/api"
	"github.com/cocofhu/grasp/internal/models"
	projectapi "github.com/cocofhu/grasp/internal/project/api"
	"github.com/cocofhu/grasp/internal/prompts"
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
	Sessions       workflowapiport.Sessions
	SessionRecords SessionRunRecords

	// AgentNodeHardCap is the platform limit for visits without a canvas override.
	AgentNodeHardCap time.Duration

	modelsForLaunch modelconfigapi.Selection
	projects        projectapi.Lookup
	workflows       workflowLaunchCatalog
	db              *gorm.DB
	host            *mcp.Host
	store           mcp.WorkflowStore
	broker          *Broker
	// sem bounds the number of runs actively executing (in the "running"
	// state). Its capacity follows the effective max_sandboxes and can be
	// changed at runtime via SetMaxConcurrent (settings page).
	sem *sema
	// wake coalesces signals to drain the queued-run backlog.
	wake        chan struct{}
	cleanupWake chan struct{}
	stop        chan struct{}
	lifecycleMu sync.Mutex
	started     bool
	stopped     bool

	// deferredSessions briefly backs off runs waiting for session capacity.
	// The queue and visit cursor remain durable in the run record.
	sessionLocks     [64]sync.Mutex
	admissionMu      sync.Mutex
	deferredSessions map[string]time.Time
	active           map[string]bool

	// autoRetryMax bounds retries of transport failures for each node.
	autoRetryMax atomic.Int64

	// haltMu guards halted: when true the dispatcher stops admitting work and
	// running drivers requeue their run at the next node boundary.
	haltMu sync.RWMutex
	halted bool

	// defaultVarsLookup, when set, returns a workflow's default variables so
	// StartRun can seed them into vars.* before Graph.Variables and launch
	// inputs overlay. Optional (nil = no default seed).
	defaultVarsLookup func(workflowID string) []models.WorkspaceVariable

	// auditRecorder, when set, receives lifecycle events
	// (run terminal states). Fail-open is the recorder's job.
	auditRecorder func(rec auditapi.Record)

	// failures aggregates run_error.json for a failed run. Optional in tests
	// (nil falls back to a short-lived RunService on e.db).
	failures RunFailureAggregator

	// skills looks up Agents for the agent_profile runtime gate.
	skills SkillLookup

	// blobs externalizes PromptImage bytes (optional in unit tests).
	blobs blob.Store
}

// SetBlobStore wires attachment externalization for StartRun / react turns.
func (e *Engine) SetBlobStore(store blob.Store) { e.blobs = store }

// New creates the engine and its scheduling state for Start.
func New(db *gorm.DB, host *mcp.Host, store mcp.WorkflowStore, maxRuns int, modelsForLaunch modelconfigapi.Selection, projects projectapi.Lookup, workflows workflowLaunchCatalog) *Engine {
	return &Engine{
		db: db, active: make(map[string]bool), host: host, store: store,
		modelsForLaunch: modelsForLaunch,
		projects:        projects,
		workflows:       workflows,
		broker:          NewBroker(), sem: newSema(maxRuns),
		wake: make(chan struct{}, 1), cleanupWake: make(chan struct{}, 1), stop: make(chan struct{}),
	}
}

// Start reconciles interrupted Runs before dispatching the queued backlog.
func (e *Engine) Start() {
	e.lifecycleMu.Lock()
	if e.started || e.stopped {
		e.lifecycleMu.Unlock()
		return
	}
	e.started = true
	e.attachHost()
	e.lifecycleMu.Unlock()

	// No live driver can be admitted until the one-time takeover succeeds.
	if e.reconcileSessionRuns() {
		e.startSessionCleanup()
		go e.dispatch()
	}
}

// attachHost registers the engine as the owner of workflow run namespaces on
// the artifact MCP host.
func (e *Engine) attachHost() {
	e.host.AddScopeSource(e.runScope)
	e.host.SetDownstreamSource(e.runDownstream)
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

// SetAuditRecorder wires audit recording for run lifecycle events.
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
