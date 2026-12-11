package acp

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/cocofhu/grasp/internal/prompts"
)

// RecoverWorkflowTurn collects the outcome of an operation that was already
// submitted to this bridge. A different or missing operation is never sent.
func (c *ACPClient) RecoverWorkflowTurn(ctx context.Context, id string, events *EventLogReader, onEvent func(json.RawMessage)) (*ChatResult, error) {
	state, ok := c.WaitBridgeKnown(ctx, 15*time.Second)
	if !ok {
		return nil, prompts.NewError(prompts.StatusTurnInterrupted, prompts.Args{"Cause": ErrConnClosed})
	}
	if state.RunningOpID == id {
		if err := c.AwaitTurn(ctx, id); err != nil {
			return nil, err
		}
	}
	history, _, err := events.Raw(ctx)
	if err != nil {
		return nil, err
	}
	frames := workflowTurnFrames(history, id)
	if len(frames) == 0 {
		return nil, prompts.NewError(prompts.StatusRestartStopped, nil)
	}
	result, err := c.ReplayTurn(frames)
	result.OpID = id
	if err != nil {
		return result, err
	}
	if onEvent != nil {
		for _, frame := range frames {
			onEvent(frame)
		}
	}
	return result, nil
}

func workflowTurnFrames(history []json.RawMessage, id string) []json.RawMessage {
	for _, frames := range SplitFramesByPromptBegin(history) {
		for i, raw := range frames {
			frame := decodeFrame(raw)
			if frame.ev.Type == bridgeEventPromptBegin && frame.OpID == id {
				return frames[i:]
			}
		}
	}
	return nil
}

// WaitBridgeKnown waits until the bridge has reported its queue state on this
// connection (the bridge broadcasts it right after connect). Returns false when
// none arrived within wait or the connection closed.
func (c *ACPClient) WaitBridgeKnown(ctx context.Context, wait time.Duration) (BridgeState, bool) {
	deadline := time.NewTimer(wait)
	defer deadline.Stop()
	tick := c.pollingTicker(50 * time.Millisecond)
	defer tick.Stop()
	for {
		if st := c.BridgeState(); st.Known {
			return st, true
		}
		select {
		case <-tick.C:
		case <-deadline.C:
			return BridgeState{}, false
		case <-ctx.Done():
			return BridgeState{}, false
		case <-c.done:
			return BridgeState{}, false
		}
	}
}

// AwaitTurn waits for turn opID, started by an earlier client of this bridge
// (a control-plane process that has since exited), to finish. It does not
// aggregate the turn: frames from before this client connected are gone, so
// callers rebuild the result from the event log afterwards.
//
// The same silence watchdog as runTurn applies, and when ctx ends or the bridge
// goes silent the turn is cancelled on the bridge before returning.
func (c *ACPClient) AwaitTurn(ctx context.Context, opID string) error {
	if !c.IsConnected() {
		return fmt.Errorf("%w: not connected", ErrConnClosed)
	}
	release := c.acquireReader()
	defer release()
	idle := c.agentIdle()
	watch := legacyWatch(idle)
	heartbeats := false
	idleC, idleReset, idleStop := newIdleWatch(watch)
	defer func() { idleStop() }()
	// prompt_done can precede acquireReader; the queue_state mirror updates even without readers.
	tick := c.pollingTicker(time.Second)
	defer tick.Stop()
	for {
		select {
		case raw := <-c.eventCh:
			f := c.decode(raw)
			switch f.Op {
			case bridgeOpEvent:
				if f.OpID != opID {
					continue
				}
				idleReset()
				if f.ev.Type == bridgeEventPromptDone {
					c.lastDoneOpID.Store(opID)
					return nil
				}
			case bridgeOpLiveness:
				if f.OpID != opID {
					continue
				}
				if !heartbeats && idle > 0 {
					heartbeats = true
					idleStop()
					watch = bridgeLostAfter
					idleC, idleReset, idleStop = newIdleWatch(watch)
				} else {
					idleReset()
				}
			case bridgeOpUnset, bridgeOpConnected, bridgeOpError, bridgeOpSteerAck, bridgeOpQueueState, bridgeOpCancelAck:
			}
		case <-tick.C:
			if st := c.BridgeState(); st.Known && st.RunningOpID != opID {
				return nil
			}
		case <-idleC:
			if !c.CancelTurnAndWait(opID, cancelAckWait) {
				c.setDesynced()
			}
			return fmt.Errorf("%w: no frame from the sandbox for %s", ErrChatIdle, watch)
		case <-ctx.Done():
			if !c.CancelTurnAndWait(opID, cancelAckWait) {
				c.setDesynced()
			}
			return context.Cause(ctx)
		case <-c.done:
			return fmt.Errorf("%w while awaiting turn", ErrConnClosed)
		}
	}
}

// ReplayTurn folds one persisted turn (frames from its prompt_begin through
// prompt_done, as returned by FirstTurnFrames) into a ChatResult with the same
// outcome rules as a live turn: a stuck stop is ErrAgentStuck and an empty
// timed-out turn is ErrSandboxTurnTimeout.
func (c *ACPClient) ReplayTurn(frames []json.RawMessage) (*ChatResult, error) {
	result := &ChatResult{language: c.language}
	done := false
	for _, raw := range frames {
		if c.dispatchEventData(raw, result) {
			done = true
		}
	}
	if !done {
		return result, fmt.Errorf("%w: turn has no prompt_done in the event log", ErrConnClosed)
	}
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
