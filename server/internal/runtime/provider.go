// Package runtime executes agent/react nodes behind an ExecProvider
// abstraction. ProviderRegistry routes agent_profile.acpBackend to one of four
// ACP backends (cursor, claude_code, codebuddy, trae, opencode) sharing baseACPProvider
// logic. Production runs real CLI bridges in per-node Docker sandboxes; fake-
// bridge E2E tests in this package exercise the same path without live CLIs.
package runtime

import (
	"context"
	"errors"
	"time"

	"github.com/cocofhu/grasp/internal/blob"
	"github.com/cocofhu/grasp/internal/lang"
	"github.com/cocofhu/grasp/internal/mcp"
	"github.com/cocofhu/grasp/internal/modelrouting"
	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/prompts"
	"github.com/cocofhu/grasp/internal/sandbox"
	"github.com/cocofhu/grasp/internal/workspacechanges"
)

// Options configures the execution providers (mainly the sandbox backend).
type Options struct {
	WorkspaceChanges *workspacechanges.Service
	// InstallationID scopes workflow sandboxes to this Grasp installation.
	InstallationID string
	// RecordUsage receives each actual turn before result aggregation or retry.
	// Implementations must use the operation id to make replay idempotent.
	RecordUsage  func(NodeReq, *sandbox.ChatResult, error)
	ModelBinding func(string, *modelrouting.Binding) (modelrouting.Resolved, error)
	// GatewayURL is the sandbox-gateway control-plane base URL (e.g.
	// http://127.0.0.1:8899) approving calls to create/manage sandboxes.
	GatewayURL string
	// GatewayAPIKey is the optional bearer token for the gateway (empty when
	// the gateway runs with auth disabled).
	GatewayAPIKey string
	// Gateway shares named routing and local transport listeners across all
	// execution providers and the interactive sandbox service.
	Gateway *sandbox.GatewayClient
	// Env is the vendor-neutral set of environment variables injected into
	// every sandbox (protocol config.env channel).
	Env map[string]string
	// ChatIdleTimeout is the boot value of the Agent no-activity limit N sent
	// to the sandbox bridge each turn (0 disables); SetIdleTimeout overrides it
	// at runtime from the settings page.
	ChatIdleTimeout time.Duration
	// NodeHardCap is the total time limit of a node with no config.timeout
	// (0 → DefaultNodeHardCap).
	NodeHardCap time.Duration
	// SandboxMaxAttempts caps how many times a node is (re)attempted when a
	// retryable sandbox/ACP fault occurs (create/ready/connect/mid-turn crash).
	// <=1 disables retry (single attempt).
	SandboxMaxAttempts int
	// SandboxRetryBackoff is the base backoff between sandbox retries; the wait
	// grows exponentially (base * 2^(attempt-1)) and is capped internally.
	SandboxRetryBackoff time.Duration
	// SandboxCreateTimeout bounds how long Create waits for the gateway to report
	// a running sandbox. Must stay >= the gateway's FinalizeTimeout so approving
	// does not give up during a slow cold-start. 0 → Manager default.
	SandboxCreateTimeout time.Duration
	// MCPEndpoint is the grasp-tool MCP base URL reachable from inside
	// a sandbox container (e.g. http://host.docker.internal:8090).
	MCPEndpoint string
	// InjectStore holds short-lived ConfigHome .tgz for gateway bundleUrl inject.
	InjectStore *sandbox.BundleStore
	// Runtime is the sandbox runtime bundle shared with the sandbox service.
	Runtime *sandbox.RuntimeBundle
	// SSHKeyFile is the persistent data-plane private key shared by sandboxes.
	SSHKeyFile string
	// DataPlanePassword returns one sandbox's token for SSH password recovery.
	// Empty means that sandbox has no password fallback.
	DataPlanePassword func(sandboxID string) string
	// Blobs resolves blob:{id} attachments for ACP chat turns.
	Blobs blob.Store
	// ProfilesRoot is where agent_profile rules live (<root>/<profile>/rules.md),
	// copied into the per-node /root/.cursor mount.
	ProfilesRoot string
	// SharedAgent, when set, returns the workspace shared Agent baseline used
	// as the extend layer before overlaying the Agent.
	SharedAgent func() SharedAgentView
	// CredentialKeys returns registered credential bindings, including empty
	// slots. Run-scoped env entries cannot shadow these keys.
	CredentialKeys func() map[string]struct{}
	// CredentialReferences resolves ${credential:<id>} placeholders in MCP
	// headers/command/env without exposing values as global environment keys.
	CredentialReferences func() map[string]string
	// SelectedCredential resolves explicitly selected extra environment credentials.
	SelectedCredential SelectedCredentialFunc
	// GitCredential also resolves the credential host for repository authorization.
	GitCredential GitCredentialFunc
	// Project reads a repository's current credential and commit author by id.
	// Nil or a miss clones the run's snapshot without either.
	Project func(id string) (*models.Project, bool)
	// RunSandboxEnvForRun, when set, returns the immutable StartRun sandbox env
	// snapshot for this Run (plaintext). Applied in acpProvider.spec after Agent
	// env and before mergeAuthEnv / mcpVars / passwords / CONFIG_ROOT so run-level
	// keys overlay shared+Agent but never win over platform reserved write-backs.
	// Only workflow openSandbox paths should wire this; Agent Studio / interactive
	// test / Solo must leave it nil so run env does not leak.
	// KeepAliveForReview reuses an already-created sandbox and therefore keeps
	// the environ from create time (no hot update); a later new sandbox for the
	// same Run re-reads this snapshot.
	RunSandboxEnvForRun func(runID string) []models.EnvEntry
	// PublicAdvertise is the browser-facing base URL (preview proxy / pick.js).
	PublicAdvertise string
	// CodexLogins installs and keeps current the sandbox copy of a workspace
	// Codex login (no refresh token). Nil strips the refresh token without
	// platform renewal (tests).
	CodexLogins *CodexLoginHub
}

// SharedAgentView is the runtime-facing slice of the shared Agent config
// needed for extend→overlay (avoids importing services into every call site).
type SharedAgentView struct {
	AcpBackend   string
	ModelBinding *modelrouting.Binding
	MCP          []SharedMCPView
	Env          map[string]string
	Layout       SharedLayoutView
	WorkDir      string // host path to shared workspace/, empty if none
}

// SharedMCPView mirrors one MCP entry from shared agent.json.
type SharedMCPView struct {
	Name    string
	URL     string
	Headers map[string]string
	Command string
	Args    []string
	Env     map[string]string
}

// SharedLayoutView mirrors shared layout fields.
type SharedLayoutView struct {
	ConfigRoot   string
	WorkspaceDir string
}

// NodeReq is the resolved request to execute one agent/react node.
type NodeReq struct {
	UsagePhase   string // defaults to production; reply/wrap-up methods set interactive
	RunID        string
	WorkflowID   string
	WorkflowName string
	Token        string // run-scoped MCP token, injected to the sandbox
	NodeID       string
	NodeType     string
	// Caps is the Agent's capability snapshot for this run (nil for non-Agent nodes).
	Caps *models.AgentCapabilities
	// Language selects platform text for this node from the run's snapshot.
	Language lang.Tag
	Config   map[string]any
	Vars     map[string]any
	// Repos are the run's repositories frozen at start, in clone order.
	Repos                    []models.SessionRepo
	WorkspaceChangeIteration int
	WorkspaceChangeTurnID    string
	workspaceTurn            *workspaceTurn
	// PromptImages are vars-referenced image attachments collected by the engine
	// for the node's first streamChat turn (react open / agent / rehydrate).
	PromptImages []models.PromptImage
	// KeepAliveForReview asks the provider to PARK the node's live sandbox +
	// ACP session after a successful RunAgent (instead of retiring it), so the
	// engine can drive an interactive post-run ReAct review phase (or a
	// downstream approval gate's ReAct reject) in the SAME sandbox without a
	// cold restart. The parked session is keyed runID|nodeID (reactKey) and is
	// retired only on review finish / gate approve / run abort.
	KeepAliveForReview bool
	// Downstream lists the nodes that consume this node's handoff (pass-through
	// branch/set_var nodes resolved). Empty = no handoff required.
	Downstream []models.HandoffTarget
	// UpstreamHandoff is the handoff left by the node that routed here, if any.
	UpstreamHandoff *models.UpstreamHandoff
	// ReattachSandbox names the still-running sandbox of this visit after a
	// control-plane restart. RunAgent's first attempt reconnects to it and
	// waits for the agent's turn instead of creating a sandbox.
	ReattachSandbox string
	// ChatRoute is the model this chat turn should use. Nil or Set false means
	// the visit has not chosen one. ModelID empty is the Agent primary model.
	ChatRoute *ChatRoute
	// AppliedRoute is the route last given to the sandbox. A failed switch
	// rolls the sandbox back to it. Nil means the visit default.
	AppliedRoute *ChatRoute
	// ResetToDefaultModel clears a shared sandbox back to this node's primary
	// model before an automatic turn or a visit that never switched.
	ResetToDefaultModel bool
	// LiveTurn is set for platform-classified turns. Nil identifies legacy
	// queued turns whose Live intent was encoded only in the prompt.
	LiveTurn *bool
	// LiveEdits marks a visit that ran Live sessions. A clarify Agent's
	// adopted Live source edits are committable at CheckGit even though the
	// Agent never commits code otherwise.
	LiveEdits bool
	// UserSkill is the explicit skill selection for this human turn.
	UserSkill string
	// VisitorContextReset is a pending control action on an isolated visitor lane.
	VisitorContextReset string
}

// ChatRoute is one visit's model choice. It is not an Agent binding.
type ChatRoute struct {
	ConfigurationID string
	Backend         string
	ModelID         string
	ReasoningEffort string
	ServiceTier     string
	Set             bool
}

// GitInfo is the VCS-agnostic push detection result.
type GitInfo struct {
	Pushed    bool   `json:"pushed"`
	PushedSHA string `json:"pushedSha,omitempty"`
	Branch    string `json:"branch,omitempty"`
	MrURL     string `json:"mrUrl,omitempty"`
	// Repos carries per-repo git info in multi-repo (flat) mode; empty in
	// single-repo mode (where the top-level Branch/Pushed describe the run).
	Repos []RepoGit `json:"repos,omitempty"`
}

// RepoGit is one repository's git info in multi-repo mode.
type RepoGit struct {
	Name      string `json:"name"`
	Branch    string `json:"branch,omitempty"`
	Pushed    bool   `json:"pushed"`
	PushedSHA string `json:"pushedSha,omitempty"`
}

// NodeResult is the outcome of executing an agent/react node.
type NodeResult struct {
	OutputMd string
	Outputs  map[string]any
	Events   []models.AcpEvent
	Git      *GitInfo
	// Usage is token accounting accumulated across chat turns in this provider
	// call (nil = none reported). Engine merges it into the StateRun by adding
	// components so multi-turn react visits accumulate without double-counting.
	Usage *models.TokenUsage
	// UsageByModel is the per-model breakdown paired with Usage (after ingest
	// weak-key merge / ACP_BRIDGE_MODEL backfill).
	UsageByModel models.TokenUsageByModel
	// Execution is the route of the attempt that produced this result; nil
	// when no sandbox connection was established.
	Execution *models.ChatExecution
}

// ReactTurn is the outcome of one react dialogue turn (open or reply). The
// clarification is agent-driven: as long as the agent keeps raising structured
// Questions (via the ask_question MCP tool) the dialogue pauses for the human
// to choose; a turn with no Questions (or a forced/round-capped finish) sets
// Done, at which point the produces contract has been ensured and Result holds
// the node's outputs/artifacts.
type ReactTurn struct {
	Msg         string
	FailureKind models.ReplyFailureKind
	Questions   []models.ReactQuestion
	Forms       []models.ReactForm
	Done        bool
	Result      NodeResult        // populated when Done (outputs/git)
	Events      []models.AcpEvent // this turn's event log (live/persisted timeline)
	// Usage is this provider call's token delta (open/reply/finish chats).
	// Engine adds it onto the StateRun so mid-turn pauses still surface usage.
	Usage *models.TokenUsage
	// UsageByModel is the per-model breakdown paired with Usage.
	UsageByModel models.TokenUsageByModel
	// Execution is frozen from the live CLI connection, not current Agent
	// defaults. DurationMs covers this provider call, including finish chats.
	Execution  *models.ChatExecution
	DurationMs int64
	// SetupErr is set when the sandbox/ACP session could not be acquired
	// (container create, image pull, connect handshake). Distinct from a normal
	// clarify pause where the agent raises Questions via ask_question.
	SetupErr error
	// Err records execution/finish failures (including non-Done Live turns
	// whose partial source edits must not be treated as accepted). Distinct
	// from SetupErr.
	Err error
	// Interrupted marks a turn that did not finish on its own (sandbox or
	// platform timeout, cancel): Msg is partial and must not read as 已完成.
	Interrupted bool
	// Handoffs are narrations sealed before a same-turn continuation. They are
	// persisted as earlier agent rows; Msg is only the latest segment.
	Handoffs []string
	// OpID is the sandbox turn id of this reply, persisted on the agent
	// message so a later refresh can match it to the bridge.
	OpID string
	// ModelNotice is a stable code when this turn's model switch rolled back.
	ModelNotice string
	// RouteApplied is true when a live session was aligned before the prompt.
	RouteApplied bool
}

// ChatRouteAligner aligns a parked visit's sandbox to ChatRoute before the
// next prompt. notice is empty on success. aligned is false when no session
// exists yet. A rollback returns notice and a nil error so the turn continues.
type ChatRouteAligner interface {
	AlignChatRoute(ctx context.Context, req NodeReq) (notice string, aligned bool, err error)
}

// ExecProvider runs the two user-defined agent node kinds.
type ExecProvider interface {
	// Name identifies the provider.
	Name() string
	// RunAgent executes an autonomous agent node to completion.
	RunAgent(ctx context.Context, req NodeReq) (NodeResult, error)
	// ReactOpen produces the agent's opening turn of a react dialogue.
	ReactOpen(ctx context.Context, req NodeReq) ReactTurn
	// ReactReply advances a react dialogue with a human reply. When force is
	// true the caller (user "finish early") asks the agent to wrap up and the
	// turn finishes regardless of any further questions.
	ReactReply(ctx context.Context, req NodeReq, history []models.ReactMessage, human string, images []models.PromptImage, force bool) ReactTurn
}

// ReactResumer is an optional provider capability: open a react dialogue
// carried over from an interrupted visit (从失败位置继续) in a fresh sandbox,
// primed with that dialogue so the Agent continues where it stopped.
// Providers without it open the visit like a new one (ReactOpen).
type ReactResumer interface {
	ReactResume(ctx context.Context, req NodeReq, history []models.ReactMessage) ReactTurn
}

// ReviewProvider is an optional provider capability for the post-run ReAct
// review phase: a single in-place edit turn against a parked session that does
// NOT finish/close the node (unlike ReactReply's clarify semantics). The engine
// type-asserts for it; a provider without it degrades to no interactive review.
type ReviewProvider interface {
	// ReviseInPlace sends one human turn (annotations folded into `human`) to
	// the parked session for req's node, re-prompts the agent to persist its
	// structured product, and keeps the session alive for further edits. The
	// returned turn is never Done — finishing is a separate force step handled
	// by ReactReply.
	ReviseInPlace(ctx context.Context, req NodeReq, history []models.ReactMessage, human string, images []models.PromptImage) ReactTurn
	// CheckGit settles the parked session's working trees once the node's
	// execution ended. When the node may commit (Caps.CommitsCode, or a
	// clarify Agent with LiveEdits) and a repo is dirty, the agent is asked once to commit what
	// matters (temp files stay untracked); already-committed working branches
	// are then pushed. Best-effort: never fails the node. Msg is non-empty
	// only when the agent was actually asked.
	CheckGit(ctx context.Context, req NodeReq) ReactTurn
	// EnsureHandoff makes sure the node's node_complete mark is newer than its
	// last product or code change. A stale or missing mark is cleared and the
	// agent is re-prompted (with the handoff requirement when the node has a
	// downstream). No-op without a parked session. Best-effort: the engine
	// decides what a still-missing mark means.
	EnsureHandoff(ctx context.Context, req NodeReq) ReactTurn
	// HasLiveSession reports whether a parked session is currently held for
	// (runID, nodeID) — used to decide whether an approval gate can offer the
	// ReAct reject entry (upstream session still alive).
	HasLiveSession(runID, nodeID string) bool
	// RetireSession closes and retires the parked session for (runID, nodeID),
	// if any (e.g. an approval gate approve that supersedes upstream review).
	RetireSession(runID, nodeID string)
}

// ReviewTurnCanceller is an optional provider capability: abort the in-flight
// ACP turn on a parked review session without retiring the session (轮级 Cancel).
// Bridge session/cancel also clears the sandbox PromptQueue.
type ReviewTurnCanceller interface {
	CancelSessionTurn(runID, nodeID string)
}

// ErrVisitorsFull is the sandbox refusing another visitor chat.
var ErrVisitorsFull = errors.New("visitor chats full")

// ErrNoParkedSession means the node has no live parked session to branch a
// visitor chat from (the review/clarify session has ended).
// ErrNodeTakenOver is the cancel cause the engine puts on an auto Agent's
// RunAgent ctx when the user interrupts the node. The provider parks the live
// sandbox session (instead of retiring it) and returns this error; the engine
// turns it into a manual review-style session, never a failure or retry.
var ErrNodeTakenOver = errors.New("node taken over by user")

var ErrNoParkedSession = prompts.NewError(prompts.RuntimeNoParkedSession, nil)

// VisitorLaneProvider is an optional provider capability for share-link
// visitors: each lane is an extra bridge chat in the node's parked sandbox, so
// visitors get their own Agent context while editing the same workspace.
type VisitorLaneProvider interface {
	// VisitorTurn sends one human turn on lane, opening the lane's chat on
	// first use; prelude is prepended only to the lane's first prompt.
	// onProgress receives the in-flight turn's events.
	VisitorTurn(ctx context.Context, req NodeReq, lane, prelude, human string, images []models.PromptImage, onProgress func(events []models.AcpEvent, busy bool)) ReactTurn
	// CancelVisitorTurn aborts the lane's in-flight turn, keeping its chat.
	CancelVisitorTurn(runID, nodeID, lane string)
	// RetireVisitorLane closes one lane's chat; idempotent.
	RetireVisitorLane(runID, nodeID, lane string)
}

// BridgeStatus is the sandbox bridge's own view of a parked session's turns.
type BridgeStatus = sandbox.BridgeState

// SessionBridgeInspector is an optional provider capability: read what the
// sandbox bridge itself reports for a parked session (which can disagree with
// the platform FIFO after a turn the platform gave up on) and abort the turn
// the bridge is running.
type SessionBridgeInspector interface {
	// SessionBridgeState returns ok=false when no live session is parked.
	SessionBridgeState(runID, nodeID string) (BridgeStatus, bool)
	// AbortSessionTurn cancels the bridge's running turn and waits for the
	// bridge to confirm; false when it did not.
	AbortSessionTurn(runID, nodeID string) bool
}

// VisitorSessionBridgeInspector reports the native steer capability for a
// share-link visitor lane. Visitor lanes use a separate bridge chat inside
// the parked sandbox.
type VisitorSessionBridgeInspector interface {
	VisitorSessionBridgeState(runID, nodeID, lane string) (BridgeStatus, bool)
}

// LiveEventSource is an optional provider capability: read a running node's
// full event log straight from its live sandbox. The engine type-asserts for
// it so non-sandbox providers (tests) simply have no live source.
//
// ok=false with err=nil means the node is not live here (caller falls back to
// the persisted snapshot). ok=false with err!=nil means a live sandbox was
// registered but the bridge read failed — callers must surface that error
// rather than treating it as an empty timeline.
type LiveEventSource interface {
	LiveNodeEvents(ctx context.Context, runID, nodeID string) (events []models.AcpEvent, ok bool, err error)
}

// LiveEventPageSource extends LiveEventSource with cursor/limit pagination.
type LiveEventPageSource interface {
	LiveEventSource
	LiveNodeEventsPage(ctx context.Context, runID, nodeID, cursor string, limit int) (events []models.AcpEvent, nextCursor string, hasMore, ok bool, err error)
}

// RunAborter is an optional provider capability: tear down any live sessions
// (and their sandboxes) still held for a run when it ends without completing
// normally — e.g. cancelled/failed while paused for human input at a react
// node. Without this the react sandbox stays registered (busy) and is never
// reclaimed. The engine type-asserts for it, so non-sandbox providers no-op.
type RunAborter interface {
	AbortRun(runID string)
}

// RunSandboxInfo describes a per-run node sandbox so it can be recorded in the
// platform sandbox store and shown in the sandbox UI while the node runs.
type RunSandboxDiagnostics interface {
	BindRunDiagnostics(context.Context, string, string, string, sandbox.Spec, string, bool)
	RunDiagnosticLoginTarget(string, *sandbox.Sandbox) CodexFileIO
}

type RunSandboxInfo struct {
	Iteration      int
	Name           string
	Profile        string
	RunID          string
	WorkflowID     string
	WorkflowName   string
	NodeID         string
	Host           string
	ACPPort        int
	CodeServerPort int
	RepoURL        string
	// HomeDir is the host cursor-home dir bind-mounted into the container; the
	// store keeps it so it can be removed when the sandbox is finally destroyed.
	HomeDir string
	// Token is the run-scoped secret also injected as container PASSWORD for
	// code-server; SandboxProxy uses it for IDE auto-login.
	Token string
	// Shared marks the run's shared sandbox.
	Shared bool
}

// RunResourceCanceller removes saved environments only on explicit cancellation.
type RunResourceCanceller interface {
	CancelRunResources(context.Context, string) error
}

// SandboxRegistry records and clears live per-run node sandboxes. It is
// implemented by the platform SandboxService so per-run (ephemeral) node
// sandboxes appear in the same sandbox list as Solo sandboxes.
// Optional: when nil (e.g. unit tests), run sandboxes stay invisible.
type SandboxRegistry interface {
	RegisterRunSandbox(info RunSandboxInfo)
	UnregisterRunSandbox(name string)
}

// RunSandboxBeginner is an optional registry capability: record a per-run node
// sandbox as "creating" BEFORE the (slow) gateway provisioning completes, so it
// is visible in the sandbox list and the node's live log as "starting" instead
// of a 404 during the cold-start window. On success the row is adopted by
// RegisterRunSandbox (real id + "running"); on failure it is removed by
// UnregisterRunSandbox. When the registry does not implement this (e.g. test
// fakes), run sandboxes only appear once running.
type RunSandboxBeginner interface {
	BeginRunSandbox(info RunSandboxInfo) error
}

// ErrSandboxCapacity matches a BeginRunSandbox rejection caused by the shared
// sandbox limit. The node waits for a free slot instead of failing.
var ErrSandboxCapacity = errors.New("sandbox capacity full")

// RunSandboxRetirer is an optional registry capability: instead of destroying a
// finished run's node sandbox immediately, keep the container alive and set an
// idle-TTL deadline so it can be inspected (terminal / IDE / ACP / container
// logs) for debugging before the sweeper reclaims it. The provider type-asserts
// for it and falls back to UnregisterRunSandbox + immediate destroy when absent.
type RunSandboxRetirer interface {
	RetireRunSandbox(name string)
}

// RunSandboxRecovery keeps idle save/restore independent of workflow state.
// A found environment is never discarded just because reconnect is delayed.
type RunSandboxRecovery interface {
	ResumeRunSandbox(context.Context, string, string) (*sandbox.Sandbox, bool, bool, error)
	AcquireRunSandbox(context.Context, string) (func(), error)
	ParkRunSandbox(string)
}

// RunSandboxLogArchiver is an optional capability (SandboxService / provider
// forwarder): before AggregateRunFailure, best-effort archive live container
// logs so CAPA failures after retire still have sandbox_logs.
type RunSandboxLogArchiver interface {
	ArchiveRunSandboxLogs(ctx context.Context, runID string) (archived int, degradeNote prompts.Key)
}

// SandboxRegistrar is the optional provider capability used to inject the
// registry after construction (the SandboxService is built after the
// provider in main). main type-asserts the provider for it.
type SandboxRegistrar interface {
	SetSandboxRegistry(r SandboxRegistry)
}

// NewProvider builds the multi-backend ProviderRegistry. Routing is driven by
// each Agent's acpBackend field.
func NewProvider(host *mcp.Host, opts Options) ExecProvider {
	return NewProviderRegistry(host, opts)
}
