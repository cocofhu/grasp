package acp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sync/atomic"
	"time"

	"github.com/google/uuid"

	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/prompts"
)

// ErrSandboxTurnTimeout marks a turn the sandbox bridge itself aborted. It wraps
// ErrChatIdle so callers that retry stuck turns treat both the same.
var ErrSandboxTurnTimeout = fmt.Errorf("sandbox turn timeout: %w", ErrChatIdle)

// cancelAckWait bounds how long an aborted turn waits for the bridge to confirm
// the cancel. A var so tests can shrink it.
var cancelAckWait = 15 * time.Second

// BridgeState is the client-side mirror of the bridge's queue_state.
type BridgeState struct {
	// Known is false until the first queue_state frame arrives.
	Known bool
	Busy  bool
	// Steerable reports whether the connected agent accepts input in the
	// running turn. It comes from the bridge handshake, not queue_state.
	Steerable   bool
	RunningOpID string
	Waiting     int
	// Desynced is set when a cancel this client sent was never acknowledged;
	// the bridge may still be running a turn this client gave up on. Cleared
	// as soon as the bridge reports it is idle.
	Desynced bool
	// LastDoneOpID is the last turn this client saw finish (prompt_done).
	// BridgeState fills it so callers can tell a lagging echo of that turn
	// from a different op the bridge still reports. Not a bridge frame field.
	LastDoneOpID string
	// InFlightOpID is the op this client has already entered in runTurn when
	// the bridge mirror still echoes the previous turn (or has not named the
	// new one). Not a bridge frame field. A non-empty value means callers
	// must not treat Busy as a completed echo.
	InFlightOpID string
}

// BridgeState returns the latest mirrored queue_state. A running turn this
// client already saw finish is reported idle: the bridge sends prompt_done
// before the matching queue_state, so the mirror briefly lags. Desync left
// over from that same op is cleared with it; a different op stays.
func (c *ACPClient) BridgeState() BridgeState {
	c.stateMu.Lock()
	st := c.bridge
	c.stateMu.Unlock()
	st.LastDoneOpID = loadOpID(&c.lastDoneOpID)
	if st.Waiting == 0 && st.RunningOpID != "" && st.RunningOpID == st.LastDoneOpID {
		st.Busy = false
		st.Desynced = false
		st.RunningOpID = ""
	}
	return st
}

// TurnInFlight reports whether a chat is currently running on this client.
func (c *ACPClient) TurnInFlight() bool {
	return c.InFlightOpID() != ""
}

// InFlightOpID is the op runTurn stored for the chat currently on this client
// (empty when none). It is set before the bridge's queue_state switches off
// the previous turn.
func (c *ACPClient) InFlightOpID() string {
	return loadOpID(&c.turnOpID)
}

// SeedBridgeForTest installs a connected client's bridge mirror and turn ids
// without a websocket. inFlight is the op runTurn would have stored.
func (c *ACPClient) SeedBridgeForTest(st BridgeState, lastDone, inFlight string) {
	c.setConnected("test")
	c.lastDoneOpID.Store(lastDone)
	c.turnOpID.Store(inFlight)
	c.stateMu.Lock()
	c.bridge = st
	c.stateMu.Unlock()
}

func loadOpID(v *atomic.Value) string {
	s, _ := v.Load().(string)
	return s
}

// AbortRunning cancels whatever turn the bridge is running and waits for the
// confirmation. When a chat of this client is in flight, its own loop owns the
// event stream and finishes the turn, so only the cancel is sent.
func (c *ACPClient) AbortRunning(wait time.Duration) bool {
	if op := loadOpID(&c.turnOpID); op != "" {
		return c.send(map[string]any{"op": "cancel", "opId": op}) == nil
	}
	if !c.CancelTurnAndWait(c.BridgeState().RunningOpID, wait) {
		return false
	}
	c.stateMu.Lock()
	c.bridge.Desynced = false
	c.stateMu.Unlock()
	return true
}

func (c *ACPClient) setDesynced() {
	c.stateMu.Lock()
	c.bridge.Desynced = true
	c.stateMu.Unlock()
}

// observeQueueState updates the bridge mirror from a queue_state frame.
func (c *ACPClient) observeQueueState(raw []byte) {
	var m struct {
		Op          bridgeOp `json:"op"`
		Busy        *bool    `json:"busy"`
		QueueLength int      `json:"queue_length"`
		Running     *struct {
			OpID string `json:"opId"`
		} `json:"running"`
	}
	if json.Unmarshal(raw, &m) != nil || m.Op != bridgeOpQueueState || m.Busy == nil {
		return
	}
	c.stateMu.Lock()
	defer c.stateMu.Unlock()
	c.bridge.Known = true
	c.bridge.Busy = *m.Busy
	c.bridge.Waiting = m.QueueLength
	c.bridge.RunningOpID = ""
	if m.Running != nil {
		c.bridge.RunningOpID = m.Running.OpID
	}
	if !*m.Busy && m.QueueLength == 0 {
		c.bridge.Desynced = false
	}
}

func turnOpID(ctx context.Context) string {
	if id := models.WorkflowTurnScopeFromContext(ctx).TurnID; id != "" {
		return id
	}
	return "g-" + uuid.NewString()
}

// belongsTo reports whether f is part of the turn opID. Event frames must carry
// a matching opId; untagged errors (a rejected chat, sent only to this
// connection) and queue_state (global) always count.
func (c *ACPClient) belongsTo(f frame, opID string) bool {
	if f.OpID != "" {
		return f.OpID == opID
	}
	switch f.Op {
	case bridgeOpError, bridgeOpQueueState:
		return true
	} //exhaustive:ignore Only errors and queue state can belong to a turn without an operation ID.
	return false
}

type compactRequest struct{ id, generation string }
type compactKey struct{}

// Compact sends a control frame only after the live bridge advertises it.
// false means no native command could have run, including on legacy bridges.
func (c *ACPClient) Compact(ctx context.Context, id string) (*ChatResult, bool, error) {
	generation := c.compactGeneration.Load()
	if generation == nil || id == "" {
		return nil, false, nil
	}
	ctx = context.WithValue(ctx, compactKey{}, compactRequest{id: id, generation: *generation})
	result, err := c.runTurn(ctx, "", nil, nil, nil)
	return result, true, err
}

// turnMessage keeps control frames separate from user prompts. A replayable
// command uses its durable operation ID instead of a new chat ID.
func turnMessage(ctx context.Context, text string, images []models.PromptImage) (string, map[string]any) {
	if compact, ok := ctx.Value(compactKey{}).(compactRequest); ok {
		return compact.id, map[string]any{"op": "compact", "opId": compact.id, "compactGeneration": compact.generation}
	}
	id := turnOpID(ctx)
	msg := chatMessage(text, images, id)
	if ctx.Value(userChatCommandKey{}) == true {
		msg["op"] = "chat_command"
	} else if ctx.Value(soloChatKey{}) == true {
		msg["action"] = "solo_chat"
	}
	return id, msg
}

// runTurn sends one frame and aggregates its events into a ChatResult.
// onEvent receives the raw frames and onProgress the current aggregate.
//
// A turn that stops producing frames for the idle window, or whose ctx ends,
// is cancelled on the bridge and the client waits for the acknowledgement so
// both sides agree the turn is over. With partial content the result is
// returned with Interrupted set and the reason in ErrorText.
func (c *ACPClient) runTurn(ctx context.Context, text string, images []models.PromptImage,
	onEvent func(json.RawMessage), onProgress func(*ChatResult)) (*ChatResult, error) {
	if !c.IsConnected() {
		return nil, fmt.Errorf("%w: not connected", ErrConnClosed)
	}
	var err error
	images, err = c.prepareImages(ctx, images)
	if err != nil {
		return nil, err
	}
	release := c.acquireReader()
	defer release()
	c.drainEvents()
	opID, msg := turnMessage(ctx, text, images)
	c.turnOpID.Store(opID)
	defer c.turnOpID.Store("")
	end := &turnEnd{opID: opID, done: make(chan struct{})}
	c.turnEnd.Store(end)
	defer close(end.done)
	idle := c.agentIdle()
	turnLimitFields(msg, ctx, idle)
	c.chatToolsGeneration(ctx, msg)
	if err := c.send(msg); err != nil {
		return nil, fmt.Errorf("%w: send chat: %v", ErrConnClosed, err)
	}

	result := &ChatResult{OpID: opID, language: c.language}
	// Until the bridge proves it sends heartbeats, give it the full window it
	// needs to resume and then stop a silent Agent itself; afterwards any
	// frame gap past bridgeLostAfter means the bridge is gone.
	watch := legacyWatch(idle)
	idleC, idleReset, idleStop := newIdleWatch(watch)
	defer func() { idleStop() }()
	for {
		var raw json.RawMessage
		select {
		case raw = <-c.eventCh:
		case <-idleC:
			c.lg.Warn().Dur("watch", watch).Bool("heartbeats", result.Liveness != nil).
				Str("op_id", opID).Msg("acp bridge silent; turn abandoned")
			return c.abortTurn(result,
				prompts.Text(c.language, prompts.TurnSandboxSilent, prompts.Args{"Watch": watch.String()}),
				fmt.Errorf("%w: no frame from the sandbox for %s", ErrChatIdle, watch))
		case <-ctx.Done():
			c.lg.Warn().Err(ctx.Err()).Int("narration_bytes", len(result.Narration)).Str("op_id", opID).Msg("acp chat ctx done")
			cause := context.Cause(ctx)
			reason := prompts.Text(c.language, prompts.TurnStopped, nil)
			if errors.Is(ctx.Err(), context.DeadlineExceeded) {
				reason = prompts.Text(c.language, prompts.TurnDeadline, nil)
				if cause != ctx.Err() {
					reason = prompts.Text(c.language, prompts.TurnCutCause, prompts.Args{"Cause": cause})
				}
			}
			return c.abortTurn(result, reason, cause)
		case <-c.done:
			// The socket may close immediately after sending prompt_done. The
			// read loop has now exited, so drain its ordered buffer before
			// deciding that the turn was interrupted.
			select {
			case raw = <-c.eventCh:
			default:
				if hasContent(result) {
					result.Interrupted = true
					result.appendErrorText(prompts.Text(c.language, prompts.TurnConnectionLost, nil))
					return result, nil
				}
				return result, fmt.Errorf("%w during chat", ErrConnClosed)
			}
		}
		f := c.decode(raw)
		if !c.belongsTo(f, opID) {
			continue
		}
		switch f.Op {
		case bridgeOpEvent:
			idleReset()
			if onEvent != nil {
				onEvent(raw)
			}
			done := c.applyFrame(f, result)
			if onProgress != nil {
				onProgress(result)
			}
			if done {
				return c.finishTurn(result)
			}
		case bridgeOpLiveness:
			if result.Liveness == nil && idle > 0 {
				idleStop()
				watch = bridgeLostAfter
				idleC, idleReset, idleStop = newIdleWatch(watch)
			} else {
				idleReset()
			}
			var lv Liveness
			if json.Unmarshal(f.Data, &lv) == nil {
				result.Liveness = &lv
			}
			if onProgress != nil {
				onProgress(result)
			}
		case bridgeOpQueueState:
			if f.Busy != nil {
				result.Busy, result.BusySet = *f.Busy, true
			}
			if onEvent != nil {
				onEvent(raw)
			}
			if onProgress != nil && f.Busy != nil {
				onProgress(result)
			}
		case bridgeOpError:
			idleReset()
			errMsg := parseErrorMessage(raw)
			c.lg.Warn().Str("err", errMsg).Str("op_id", opID).Msg("acp chat error event")
			if onEvent != nil {
				onEvent(raw)
			}
			result.appendErrorText(errMsg)
			if hasContent(result) {
				return result, nil
			}
			return result, fmt.Errorf("acp error: %s", errMsg)
		} //exhaustive:ignore This loop consumes turn progress and errors. Control replies have their own waiters.
	}
}

// finishTurn turns a prompt_done into the caller-facing outcome.
func (c *ACPClient) finishTurn(result *ChatResult) (*ChatResult, error) {
	c.lastDoneOpID.Store(result.OpID)
	c.lg.Info().
		Int("narration_bytes", len(result.Narration)).
		Int("tools", len(result.ToolCalls)).
		Str("op_id", result.OpID).
		Str("stop", string(result.StopReason)).
		Msg("acp chat complete")
	if result.StopReason == stopReasonStuck {
		if result.ErrorText == "" {
			result.appendErrorText(prompts.Text(c.language, prompts.TurnAgentIdle, nil))
		}
		return result, fmt.Errorf("%w: %s", ErrAgentStuck, result.ErrorText)
	}
	if result.StopReason == stopReasonTimeout {
		if result.ErrorText == "" {
			result.appendErrorText(prompts.Text(c.language, prompts.TurnSandboxTimeout, nil))
		}
		if !hasContent(result) {
			return result, fmt.Errorf("%w: %s", ErrSandboxTurnTimeout, result.ErrorText)
		}
	}
	return result, nil
}

// abortTurn cancels the turn on the bridge, waits for the acknowledgement and
// marks the result interrupted. An unacknowledged cancel flags the client as
// desynced so callers stop assuming the sandbox is idle.
func (c *ACPClient) abortTurn(result *ChatResult, reason string, cause error) (*ChatResult, error) {
	if !c.cancelTurnAndWait(result.OpID, cancelAckWait, func(raw json.RawMessage) {
		f := c.decode(raw)
		if f.Op == bridgeOpEvent && f.OpID == result.OpID {
			c.applyFrame(f, result)
		}
	}) {
		c.lg.Warn().Str("op_id", result.OpID).Msg("acp cancel not acknowledged; sandbox marked desynced")
		c.setDesynced()
	}
	result.Interrupted = true
	result.appendErrorText(reason)
	if hasContent(result) {
		return result, nil
	}
	return result, cause
}

// CancelTurnAndWait asks the bridge to cancel turn opID (empty = whatever is
// running, plus the bridge queue) and waits up to wait for it to confirm: the
// turn's prompt_done, a cancel_ack saying it was dequeued / already gone, or
// the bridge reporting it is idle. Returns false when no confirmation arrived.
// It consumes the client's event stream, so it must not run concurrently with
// a chat on the same client.
func (c *ACPClient) CancelTurnAndWait(opID string, wait time.Duration) bool {
	return c.cancelTurnAndWait(opID, wait, nil)
}

func (c *ACPClient) cancelTurnAndWait(opID string, wait time.Duration, onFrame func(json.RawMessage)) bool {
	if !c.IsConnected() {
		return false
	}
	msg := map[string]any{"op": "cancel"}
	if opID != "" {
		msg["opId"] = opID
	}
	release := c.acquireReader()
	defer release()
	if err := c.send(msg); err != nil {
		return false
	}
	timer := time.NewTimer(wait)
	defer timer.Stop()
	for {
		select {
		case raw := <-c.eventCh:
			if onFrame != nil {
				onFrame(raw)
			}
			if c.cancelConfirmed(c.decode(raw), opID) {
				return true
			}
		case <-timer.C:
			return false
		case <-c.done:
			return false
		}
	}
}

func (c *ACPClient) cancelConfirmed(f frame, opID string) bool {
	switch f.Op {
	case bridgeOpCancelAck:
		return f.OpID == opID && (f.Status == cancelAckRemoved || f.Status == cancelAckUnknown)
	case bridgeOpQueueState:
		return f.Busy != nil && !*f.Busy
	case bridgeOpEvent:
		if f.ev.Type != bridgeEventPromptDone {
			return false
		}
		if f.OpID != "" && (opID == "" || f.OpID == opID) {
			c.lastDoneOpID.Store(f.OpID)
			return true
		}
		return false
	} //exhaustive:ignore Only an acknowledgement, an idle queue or turn completion can confirm cancellation.
	return false
}
