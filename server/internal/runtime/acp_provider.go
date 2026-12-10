package runtime

import (
	"context"
	"errors"
	"strings"
	"sync"
	"time"

	"github.com/cocofhu/grasp/internal/clicatalog"
	"github.com/cocofhu/grasp/internal/lang"
	"github.com/cocofhu/grasp/internal/mcp"
	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/prompts"
	sandbox "github.com/cocofhu/grasp/internal/sandboxgw"

	"github.com/rs/zerolog/log"
)

// liveNodeSandbox binds event-log reads to the node that owns the turn.
type liveNodeSandbox struct {
	sb       *sandbox.Sandbox
	language lang.Tag
}

// sandboxManager is the sandbox-creation seam the provider depends on. The
// real backend is *sandbox.Manager (Docker); tests inject a fake that returns
// sandboxes wired to an in-process fake ACP bridge, so the provider's retry /
// idle / react-rehydrate / harvest logic is exercised without Docker.
type sandboxManager interface {
	Create(ctx context.Context, spec sandbox.Spec) (*sandbox.Sandbox, error)
}

// errSandboxSetup wraps a failure to acquire a working sandbox + ACP session
// (container create / ACP-ready wait / connect handshake). It is a retryable
// infrastructure fault: a fresh attempt in a new container often succeeds.
var errSandboxSetup = errors.New("sandbox setup failed")

// errSandboxConfig wraps a sandbox spec failure (missing credential, invalid
// Agent config). It reads like errSandboxSetup but is not retryable: a fresh
// container gets the same config and fails the same way.
var errSandboxConfig = errors.New("sandbox setup failed")

// isRetryableSandboxErr reports whether err is a transient sandbox/ACP fault
// worth retrying in a fresh container: setup failures, a connection that
// dropped mid-turn, an idle (stuck) turn, or Cursor CLI transport/reachability
// faults. Agent-reported logic errors, the hard chat deadline
// (DeadlineExceeded), and contract misses are NOT retryable — re-running them
// would just waste a sandbox and likely fail identically.
func isRetryableSandboxErr(err error) bool {
	if err == nil || errors.Is(err, ErrCodexLoginRejected) {
		return false
	}
	return errors.Is(err, errSandboxSetup) ||
		errors.Is(err, sandbox.ErrConnClosed) ||
		errors.Is(err, sandbox.ErrChatIdle) ||
		isTransientACPTransportErr(err)
}

// isTransientACPTransportErr matches Cursor CLI / TLS reachability faults that
// surface as agent-process exit errors (not typed ErrConnClosed). A fresh
// sandbox often recovers once the upstream blip clears.
func isTransientACPTransportErr(err error) bool {
	if err == nil {
		return false
	}
	msg := err.Error()
	return strings.Contains(msg, "Failed to reach the Cursor API") ||
		strings.Contains(msg, "Client network socket disconnected before secure TLS connection was established") ||
		strings.Contains(msg, "ECONNRESET") ||
		strings.Contains(msg, "ETIMEDOUT") ||
		strings.Contains(msg, "ENETUNREACH")
}

// poisonedResumePhrases are failures that stick to one resumed native
// session while a brand-new session in the same sandbox succeeds, so the
// dialogue can drop that session and continue: Cursor CLI's stuck chat id,
// and Codex history encrypted for another login (after the account changed).
// They are intentionally not a sandbox-retry signal: RunAgent uses
// isRetryableSandboxErr and would destroy the container.
var poisonedResumePhrases = []string{"trouble connecting to the model provider", "invalid_encrypted_content"}

// isPoisonedResumeFailure reports a resume that died before producing any
// narration or tool call, with one of poisonedResumePhrases. A turn
// that already did work is left alone: that can be a one-off upstream blip,
// and dropping the session would throw away the tool context it just built.
func isPoisonedResumeFailure(res *sandbox.ChatResult, err error) bool {
	if res != nil && (strings.TrimSpace(res.Narration) != "" || len(res.ToolCalls) > 0) {
		return false
	}
	text := ""
	if err != nil {
		text = err.Error()
	}
	if res != nil {
		text += "\n" + res.ErrorText
	}
	for _, phrase := range poisonedResumePhrases {
		if strings.Contains(text, phrase) {
			return true
		}
	}
	return false
}

// isChatTimeoutErr reports whether err is the per-turn chat deadline (context
// deadline exceeded). Used to distinguish timeout truncation from contract misses
// in nudge re-prompt paths.
func isChatTimeoutErr(err error) bool {
	return errors.Is(err, context.DeadlineExceeded)
}

// isTurnTimeoutErr reports whether a chat ended because some timeout cut the
// turn: the per-turn deadline, the platform idle window or the sandbox bridge
// watchdog (ErrSandboxTurnTimeout wraps ErrChatIdle).
func isTurnTimeoutErr(err error) bool {
	return isChatTimeoutErr(err) || errors.Is(err, sandbox.ErrChatIdle)
}

// acpProvider is the ACP + Docker sandbox backend. Each agent/react node runs
// in a fresh container launched from the preset image
// (the gateway default when unset). The in-container ACP agent is
// driven via the acp-bridge WebSocket bridge (ACP JSON-RPC). Declared produces
// are harvested from the container workspace and written through the run-scoped
// grasp-tool MCP, satisfying the produces contract the engine enforces.
//
// Each node gets a per-node config-home mount (rules/skills + mcp.json) built
// from the Agent config. The run-scoped grasp-tool MCP is not
// auto-injected: an Agent opts in by convention (an MCP named "grasp-tool"),
// and the platform fills its run-scoped URL + token so artifacts stay isolated
// per run.
type acpProvider struct {
	host    *mcp.Host
	opts    Options
	mgr     sandboxManager
	backend clicatalog.Backend

	// registry, when set, records each per-run node sandbox in the platform
	// sandbox store so it shows up in the sandbox UI while the node runs.
	registry SandboxRegistry

	// emit, when set by the engine, publishes a node's in-progress ACP events
	// (the same []models.AcpEvent shape that is persisted on completion) so the
	// run detail UI can show a live agent preview while the turn runs. busy is
	// the authoritative queue_state.busy flag (true while the agent is actively
	// processing the turn) used to drive the running/idle indicator.
	emit func(runID, nodeID string, events []models.AcpEvent, busy bool)

	// bridgeLive, when set by the engine, is told that a session's ACP client
	// became reachable through SessionBridgeState / VisitorSessionBridgeState,
	// so capabilities announced at connect (steer) reach viewers right away.
	bridgeLive func(runID, nodeID, lane string)

	mu sync.Mutex
	// carry holds usage spent outside a returned turn (session rehydrate
	// priming, retried ReactOpen attempts) until the next react turn for the
	// same node reports it.
	carry    map[string]carriedUsage
	sessions map[string]*reactSession   // runID|nodeID -> live react session
	visitors map[string]*visitorLane    // runID|nodeID|lane -> share-link visitor chat
	live     map[string]liveNodeSandbox // runID|nodeID -> in-flight sandbox (for live event-log reads)
	// handoffs marks nodes whose last dialogue handoff has no confirmed
	// delivery (see handOff). Created on first use.
	handoffs map[string]bool
	// inflightACP tracks the ACP client for in-flight agent turns (not parked
	// in sessions). AbortRun closes these so Cancel-during-agent unblocks
	// streamChat instead of waiting out the node budget.
	inflightACP map[string]*sandbox.ACPClient
	// abortSeq is a provider-wide monotonic AbortRun counter and runAborts
	// the per-run abort watch (both guarded by mu). RunAgent snapshots
	// abortSeq before its first attempt; if the run was aborted after that
	// (runAborts[run].last > snapshot), it neither registers / parks a
	// session set up meanwhile (when AbortRun had nothing to tear down yet)
	// nor retries into a fresh sandbox. A later ResumeFrom of the same
	// run|node key takes a new snapshot, so it is unaffected. Entries exist
	// only while a RunAgent of the run is in flight: an abort with no watcher
	// needs no record, since every later snapshot is already past it.
	abortSeq  uint64
	runAborts map[string]*runAbortWatch
	// timeline holds platform-side ACP event snapshots while a node sandbox is
	// live. nodeEvents reads this first; cold FetchEventLog is fallback only.
	timeline *acpTimelineStore
	// inflight holds the prompt of the turn currently streaming per
	// runID|nodeID, so the LLM transcript shows the question before the turn
	// is persisted; recentTurns holds the finished bracketed turns of the same
	// key until the run ends.
	inflightMu  sync.Mutex
	inflight    map[string]InflightPrompt
	recentTurns map[string][][]models.AcpEvent
	// budgets is the Agent turn time each node execution has used.
	budgets nodeBudgets
	// stuckNotes holds, per node execution being retried after the bridge
	// stopped a stuck Agent, why it was stopped (string).
	stuckNotes sync.Map
	// shared holds the run sandboxes of shared-mode runs (process-wide; nil
	// in tests that build a provider by hand).
	shared *sharedSandboxes
}

// streamChat runs one turn (prompt + optional image attachments), streaming
// incremental events to the sink when one is configured; otherwise it falls
// back to a single blocking aggregation.
func (c *acpProvider) streamChat(ctx context.Context, acp *sandbox.ACPClient, req NodeReq, prompt string, images []models.PromptImage) (*sandbox.ChatResult, error) {
	if err := budgetErr(ctx); err != nil && ctx.Err() != nil {
		return nil, err
	}
	if registry, ok := c.registry.(RunSandboxRecovery); ok {
		c.mu.Lock()
		sb := c.live[reactKey(req)].sb
		c.mu.Unlock()
		if sb != nil {
			release, err := registry.AcquireRunSandbox(ctx, sb.Name)
			if err != nil {
				return nil, err
			}
			defer release()
		}
	}
	started := time.Now()
	c.setInflightPrompt(req, prompt, len(images), started)
	defer c.clearInflightPrompt(req)
	res, err := c.codexTurn(ctx, req, func() (*sandbox.ChatResult, error) {
		res, err := c.runChat(ctx, acp, req, prompt, images)
		c.recordChatUsage(req, res, err)
		return res, err
	})
	c.budgets.add(reactKey(req), time.Since(started))
	if berr := budgetErr(ctx); berr != nil && err != nil && errors.Is(err, context.DeadlineExceeded) {
		err = berr
	}
	if res != nil {
		res.Prompt = prompt
		res.ImageCount = len(images)
		res.StartedAt = started
		res.EndedAt = time.Now()
		c.recordRecentTurn(req, transcriptTurnEvents(res))
	}
	return res, err
}

func (c *acpProvider) recordChatUsage(req NodeReq, res *sandbox.ChatResult, err error) {
	if c.opts.RecordUsage == nil || res == nil || res.OpID == "" {
		return
	}
	c.opts.RecordUsage(req, res, err)
	if res.Usage != nil {
		res.Usage.LedgerRecorded = true
	}
}

func (c *acpProvider) runChat(ctx context.Context, acp *sandbox.ACPClient, req NodeReq, prompt string, images []models.PromptImage) (*sandbox.ChatResult, error) {
	if c.emit == nil {
		return acp.ChatStructured(ctx, prompt, images)
	}
	return acp.ChatStreamResult(ctx, prompt, images, func(r *sandbox.ChatResult) {

		busy := true
		if r.BusySet {
			busy = r.Busy
		}
		events := chatResultToEvents(r)
		if lv := r.Liveness; lv != nil {
			events = append(events, models.AcpEvent{T: len(events), Kind: models.AcpKindLiveness, Liveness: &models.AcpLiveness{
				Active: lv.Active, CPUMs: lv.CPUMs, IOBytes: lv.IOBytes,
				IdleSec: lv.IdleSec, LimitSec: lv.LimitSec, LastTool: lv.LastTool,
			}})
		}
		if c.timeline != nil {
			// Absolute current-turn snapshot from streamChat — always replace so
			// a fresh turn cannot be blocked by a longer prior-turn photo.
			c.timeline.replace(req.RunID, req.NodeID, events)
		}
		c.emit(req.RunID, req.NodeID, events, busy)
	})
}

// absorbChat folds one turn's prompt_done.usage into the StateRun-scoped
// accumulator. Only per-turn ChatResult.Usage is used — never session
// CumulativeUsage — so cross-node session reuse cannot inflate a later node.
func absorbChat(usage **models.TokenUsage, byModel *models.TokenUsageByModel, events *[]models.AcpEvent, res *sandbox.ChatResult) {
	if res == nil {
		return
	}
	if events != nil {
		*events = append(*events, transcriptTurnEvents(res)...)
	}
	if usage != nil {
		*usage = models.AddTokenUsage(*usage, res.Usage)
	}
	if byModel != nil {
		*byModel = models.AddTokenUsageByModel(*byModel, res.UsageByModel)
	}
}

type carriedUsage struct {
	usage   *models.TokenUsage
	byModel models.TokenUsageByModel
}

// carryChatUsage stashes a chat result's usage for key (nil-safe).
func (c *acpProvider) carryChatUsage(key string, res *sandbox.ChatResult) {
	if res == nil || (res.Usage == nil && res.UsageByModel == nil) {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.carry == nil {
		c.carry = map[string]carriedUsage{}
	}
	cu := c.carry[key]
	cu.usage = models.AddTokenUsage(cu.usage, res.Usage)
	cu.byModel = models.AddTokenUsageByModel(cu.byModel, res.UsageByModel)
	c.carry[key] = cu
}

// drainCarriedUsage folds any stashed usage for key into the outgoing turn.
func (c *acpProvider) drainCarriedUsage(key string, out *ReactTurn) {
	c.mu.Lock()
	cu, ok := c.carry[key]
	delete(c.carry, key)
	c.mu.Unlock()
	if !ok {
		return
	}
	out.Usage = models.AddTokenUsage(cu.usage, out.Usage)
	out.UsageByModel = models.AddTokenUsageByModel(cu.byModel, out.UsageByModel)
}

// reactSession keeps a sandbox + ACP connection alive across the human
// think-time of a multi-turn react dialogue (open → reply → … → done).
type reactSession struct {
	sb           *sandbox.Sandbox
	acp          *sandbox.ACPClient
	home         string // temp /root/.cursor host dir to clean up
	liveMu       sync.Mutex
	liveBaseline liveMarkerBaseline
	// routeConfigurationID is the group this sandbox was last primed for.
	// Empty means the node Agent's default group.
	routeConfigurationID string
	// primedEnvKeys are the env names last written into this sandbox.
	primedEnvKeys []string
	// contextLost: a model or tool switch restarted the agent without its
	// native conversation; the next reply hands the dialogue over first.
	contextLost bool
}

func newBaseACPProvider(host *mcp.Host, opts Options, backend clicatalog.Backend) ExecProvider {
	backend = NormalizeBackend(string(backend))
	gw := opts.Gateway
	if gw == nil {
		gw = sandbox.NewGatewayClient(opts.GatewayURL, opts.GatewayAPIKey)
	}
	mgr := sandbox.NewManager(gw, sandbox.ManagerOptions{
		InstallationID:    opts.InstallationID,
		WorkspaceDir:      "/root/workspace",
		InstallHelpers:    true,
		InjectStore:       opts.InjectStore,
		InjectAdvertise:   opts.MCPEndpoint,
		CreateTimeout:     opts.SandboxCreateTimeout,
		Blobs:             opts.Blobs,
		Runtime:           opts.Runtime,
		SSHKeyFile:        opts.SSHKeyFile,
		DataPlanePassword: opts.DataPlanePassword,
	})
	log.Info().Str("gateway", opts.GatewayURL).Str("acpBackend", string(backend)).
		Str("bridge", AgentRuntimeLabel(backend)).Msg("sandbox exec provider ready")
	return &acpProvider{host: host, opts: opts, mgr: mgr, backend: backend,
		sessions: map[string]*reactSession{}, live: map[string]liveNodeSandbox{},
		inflightACP: map[string]*sandbox.ACPClient{}, timeline: newAcpTimelineStore(),
		inflight: map[string]InflightPrompt{}, shared: processSharedSandboxes}
}

func (c *acpProvider) Name() string {
	return string(c.backend)
}

// sandboxAttempts is the total number of node attempts (>=1) before a retryable
// sandbox fault gives up and the node fails for real.
func (c *acpProvider) sandboxAttempts() int {
	if c.opts.SandboxMaxAttempts > 1 {
		return c.opts.SandboxMaxAttempts
	}
	return 1
}

// backoff waits before the next sandbox retry (exponential from the configured
// base, capped at 30s), aborting early if ctx is cancelled. Returns false when
// ctx ended so the caller stops retrying.
func (c *acpProvider) backoff(ctx context.Context, attempt int) bool {
	base := c.opts.SandboxRetryBackoff
	if base <= 0 {
		base = 2 * time.Second
	}
	d := base << (attempt - 1)
	if d > 30*time.Second {
		d = 30 * time.Second
	}
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-t.C:
		return true
	case <-ctx.Done():
		return false
	}
}

// emitStuckRetryNotice reports that the Agent was stopped as stuck and the node
// starts over once in a fresh sandbox.
func (c *acpProvider) emitStuckRetryNotice(req NodeReq, err error) {
	log.Warn().Str("run", req.RunID).Str("node", req.NodeID).Err(err).
		Msg("agent stuck; retrying once in a fresh sandbox")
	if c.emit != nil {
		c.emit(req.RunID, req.NodeID, []models.AcpEvent{{
			Kind:  models.AcpKindMessage,
			Title: prompts.Text(req.Language, prompts.RuntimeNoticeStuckTitle, nil),
			Text:  prompts.Text(req.Language, prompts.RuntimeNoticeStuckText, prompts.Args{"Reason": err}),
		}}, true)
	}
}

// emitRetryNotice logs a retryable sandbox fault and, when a live event sink is
// wired, pushes a visible message into the node's event stream so the retry is
// observable in the execution log (without creating a separate execution row).
func (c *acpProvider) emitRetryNotice(req NodeReq, attempt, max int, err error) {
	log.Warn().Str("run", req.RunID).Str("node", req.NodeID).
		Int("attempt", attempt).Int("max", max).Err(err).
		Msg("retryable sandbox fault; retrying in a fresh sandbox")
	if c.emit != nil {
		c.emit(req.RunID, req.NodeID, []models.AcpEvent{{
			Kind:  models.AcpKindMessage,
			Title: prompts.Text(req.Language, prompts.RuntimeNoticeFaultTitle, nil),
			Text:  prompts.Text(req.Language, prompts.RuntimeNoticeFaultText, prompts.Args{"N": attempt, "Max": max, "Reason": err}),
		}}, true)
	}
}
