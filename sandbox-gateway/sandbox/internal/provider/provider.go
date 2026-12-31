// Package provider defines the transport-agnostic agent session abstraction the
// service layer depends on. It decouples the bridge from any single CLI protocol
// (JSON-RPC over stdio, stream-json, app-server, plain text, ...) so additional
// agent transports can be added without touching the WSP wire protocol.
package provider

import (
	"context"
	"errors"
	"fmt"
	"time"

	"backend/internal/i18n"
)

// ErrTurnTimeout is the cancel cause the bridge watchdog attaches to a turn ctx
// it aborts (idle or total-duration limit). Transports that emit their own
// prompt_done report StopReasonTimeout when context.Cause(ctx) matches it.
var ErrTurnTimeout = errors.New("turn timeout")

// ErrTurnRecover is the first idle abort. The process group is killed, but the
// turn stays open: the bridge prompts the same session once more. Transports
// must not emit error_text or prompt_done for this cause.
var ErrTurnRecover = errors.New("turn recover")

// ErrTurnStuck is the watchdog's final abort of an Agent that showed no
// activity (output, CPU or IO) even after one resume, or kept repeating the
// same tool call. It wraps ErrTurnTimeout so transports treat it the same way
// apart from the stop reason.
var ErrTurnStuck = fmt.Errorf("%w: agent stuck", ErrTurnTimeout)

// ErrAgentExited is the cancel cause of a turn whose agent process exited
// under it. The turn ends failed, not interrupted: nobody stopped it, and the
// user's input must stay retryable.
var ErrAgentExited = errors.New(i18n.T(i18n.AgentExitedRetry))

// InterruptGrace bounds how long a cancelled turn may take to stop. A
// long-lived transport whose agent ignores the interrupt closes the process;
// the bridge then revives it on the native session like a crash. Prompt
// therefore returns only once the agent has stopped. A var so tests can
// shrink it.
var InterruptGrace = 15 * time.Second

// SteerTimeout bounds one native steer. The platform waits longer for the
// bridge's answer, so a slow delivery that succeeds is never taken for a
// failed one and run a second time.
const SteerTimeout = 20 * time.Second

// StopReasonTimeout is the prompt_done stopReason for a turn that ran past
// its deadline; StopReasonStuck for one stopped as stuck.
const (
	StopReasonTimeout = "timeout"
	StopReasonStuck   = "stuck"
)

// TimeoutStopReason is the prompt_done stopReason for a turn the watchdog
// aborted with cause.
func TimeoutStopReason(cause error) string {
	if errors.Is(cause, ErrTurnStuck) {
		return StopReasonStuck
	}
	return StopReasonTimeout
}

// PromptImage is a base64 image/file attachment sent with a user turn.
type PromptImage struct {
	Data     string `json:"data"`
	MimeType string `json:"mimeType"`
	Name     string `json:"name,omitempty"`
	// Ref is the platform's blob:{id}; it keys a stable on-disk location so
	// later turns and a switched model reopen the same path.
	Ref string `json:"ref,omitempty"`
	// History marks an attachment from an earlier turn re-sent so it exists
	// in this sandbox again; it is not part of the current user message.
	History bool `json:"history,omitempty"`
}

// AgentInfo is the agent/session metadata surfaced in the connected payload and
// capability handshake.
type AgentInfo struct {
	Name    string
	Title   string
	Version string

	ModelID   string
	ModelName string
}

// TokenUsage is per-model token accounting (one turn, or cumulative). Unknown
// counters stay zero. The field names align with the protocol's reserved
// optional `usage` object.
type TokenUsage struct {
	InputTokens      int64 `json:"inputTokens,omitempty"`
	OutputTokens     int64 `json:"outputTokens,omitempty"`
	CacheReadTokens  int64 `json:"cacheReadTokens,omitempty"`
	CacheWriteTokens int64 `json:"cacheWriteTokens,omitempty"`
}

// Plus is u with o's counters added.
func (u TokenUsage) Plus(o TokenUsage) TokenUsage {
	return TokenUsage{
		InputTokens:      u.InputTokens + o.InputTokens,
		OutputTokens:     u.OutputTokens + o.OutputTokens,
		CacheReadTokens:  u.CacheReadTokens + o.CacheReadTokens,
		CacheWriteTokens: u.CacheWriteTokens + o.CacheWriteTokens,
	}
}

// TurnResult summarizes one completed prompt turn.
type TurnResult struct {
	StopReason   string
	UsagePartial bool
	// Usage is keyed by modelID; nil when the transport does not report usage.
	Usage map[string]TokenUsage
}

// Session is one live agent session held by the bridge. It takes the place of a
// direct dependency on any concrete transport handle (e.g. the ACP panel).
//
// Lifecycle: Done closes when the session is no longer usable. For a long-lived
// transport that means the subprocess exited; for a one-shot transport (spawn a
// fresh process per turn) it closes only on Close/Restart or a fatal error, so
// the session stays "connected" across turns.
type Session interface {
	SessionID() string
	CWD() string
	FSRoot() string
	Info() AgentInfo

	// Prompt runs one turn: it streams session/update frames via the event
	// callback supplied at open time and finishes with prompt_done. TurnResult
	// carries this turn's usage (nil when unavailable).
	Prompt(ctx context.Context, text string, images []PromptImage) (TurnResult, error)

	// ReportsUsage reports whether this session surfaces token usage (drives
	// capabilities.session.tokenUsage).
	ReportsUsage() bool
	// CumulativeUsage is the session-level running usage (may be carried on the
	// connected payload). nil when usage is not reported.
	CumulativeUsage() map[string]TokenUsage

	// Capabilities is what this live session supports. It comes from the
	// session rather than the provider because some agents only settle it
	// during the handshake.
	Capabilities() Capabilities

	Cancel() error // cancel the in-flight turn
	Close() error  // end the session (restart / reconnect)

	// Done closes when the session is unusable (see lifecycle note above).
	Done() <-chan struct{}
	// ExitInfo reaps the session and returns the operator-facing exit banner.
	ExitInfo() (exitMsg string, err error)
}

// SessionPending is the SessionID of a session whose agent has not reported
// its native session yet (a one-shot CLI before its first turn).
const SessionPending = "oneshot-pending"

// ErrNoActiveTurn is returned by Steer when no turn is running, or the
// running turn has already reported its result.
var ErrNoActiveTurn = errors.New("no active turn")

// ErrSteerDeclined is returned by Steer when the agent hands the input back
// instead of taking it into the running turn; it runs as the next turn.
var ErrSteerDeclined = errors.New("steer declined")

// Capabilities drives the bridge's policy for a session. Only fields the
// bridge acts on belong here.
type Capabilities struct {
	// Steer means the session implements Steerer: input sent while a turn is
	// running joins that turn. Without it the platform cancels the turn and
	// runs the input as the next one.
	Steer bool
	// Resume means opening with OpenOptions.ResumeSessionID set to this
	// session's SessionID continues the same native conversation, so the
	// bridge may replace the process without losing context.
	Resume bool
	// Compact means manual compaction is supported on the native conversation.
	Compact bool
	// TurnScopedTools means the live adapter binds each platform call to
	// its originating Prompt and never needs a persistent stdio grant.
	TurnScopedTools bool
}

// SessionContinuation reports a successful native continuation that assigned
// a new session ID while preserving the previous dialogue.
type SessionContinuation interface {
	ContinuedFrom() string
}

// SessionProber checks a resumable native session before sending new work.
// Probe must be read-only and respect the deadline even if the agent hangs.
type SessionProber interface {
	Probe(context.Context) error
}

// ConfigReader is implemented by sessions whose process reads credentials or
// settings from files only when it starts. Once any of them changes, the
// bridge replaces the process before the next turn, resuming the native
// session, so a renewed login or edited config takes effect.
type ConfigReader interface {
	ConfigFiles() []string
}

// Steerer delivers input into the running turn of a session whose
// Capabilities report Steer.
type Steerer interface {
	// Steer delivers text to the running turn. Attachments must already be
	// materialized and referenced in text.
	Steer(text string) error
}
