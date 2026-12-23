package acp

import (
	"context"
	"encoding/json"
	"errors"
	"time"
)

type executionKey struct{}
type execution struct {
	id    string
	epoch int64
}
type dispatchCheckKey struct{}

// WithDispatchCheck rechecks the durable queue after potentially slow image
// preparation and reader acquisition, just before writing a new operation.
func WithDispatchCheck(ctx context.Context, check func() error) context.Context {
	return context.WithValue(ctx, dispatchCheckKey{}, check)
}

type cancelOnResumeKey struct{}

// WithCancelOnResume retries a saved cancellation only after the gateway
// proves that the named operation is still active on this conversation.
func WithCancelOnResume(ctx context.Context) context.Context {
	return context.WithValue(ctx, cancelOnResumeKey{}, true)
}

// WithExecution identifies a claimed operation independently of the model input.
func WithExecution(ctx context.Context, id string, epoch int64) context.Context {
	return context.WithValue(ctx, executionKey{}, execution{id, epoch})
}

// ExecutionIdentity returns the operation and session fence for a managed turn.
func ExecutionIdentity(ctx context.Context) (string, int64) {
	e := currentExecution(ctx)
	return e.id, e.epoch
}

func currentExecution(ctx context.Context) execution {
	e, _ := ctx.Value(executionKey{}).(execution)
	return e
}

// ErrResumePending reports loss of the observer, not loss of the operation.
var ErrResumePending = errors.New("sandbox operation is still being recovered")

var ErrTurnUnavailable = errors.New("the sandbox no longer has this chat operation")

type operationRef struct {
	OpID string `json:"opId"`
}

type bridgeSnapshot struct {
	Resumed   *bool             `json:"resumed"`
	ChatID    string            `json:"chatId"`
	SessionID string            `json:"sessionId"`
	Running   operationRef      `json:"running"`
	Queue     []operationRef    `json:"queue_entries"`
	Events    []json.RawMessage `json:"eventLog"`
}

func (s bridgeSnapshot) active(opID string) bool {
	if s.Running.OpID == opID {
		return true
	}
	for _, item := range s.Queue {
		if item.OpID == opID {
			return true
		}
	}
	return false
}

// ResumeTurn listens to the existing conversation. In particular, it never
// sends connect, chat or configuration messages that could launch an agent.
// The gateway sends a snapshot to each new authenticated observer.
func (c *ACPClient) ResumeTurn(ctx context.Context, turnID string, onEvent func(json.RawMessage)) (*ChatResult, error) {
	e := currentExecution(ctx)
	if c.chatID == "" || turnID == "" || e.id != turnID || e.epoch <= 0 || c.IsConnected() {
		return nil, ErrTurnUnavailable
	}
	release := c.acquireReader()
	defer release()
	opID := "g-" + turnID
	snapshot, err := c.observeChat(ctx, opID)
	if err != nil {
		return nil, err
	}
	result := &ChatResult{OpID: opID}
	if c.replayTurn(snapshot.Events, result, onEvent) {
		return c.finishTurn(result)
	}
	if !snapshot.active(opID) {
		return nil, ErrTurnUnavailable
	}
	// Publish the cancellation target only after the snapshot confirms it.
	defer c.trackOperation(opID, e.epoch)()
	if ctx.Value(cancelOnResumeKey{}) == true {
		if !c.CancelTurnAndWait(opID, cancelAckWait) {
			return nil, ErrResumePending
		}
		return result, context.Canceled
	}
	result, err = c.readTurn(ctx, result, c.agentIdle(), onEvent)
	if c.BridgeState().Desynced {
		return nil, ErrResumePending
	}
	return result, err
}

func (c *ACPClient) observeChat(ctx context.Context, opID string) (bridgeSnapshot, error) {
	var snapshot bridgeSnapshot
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	if err := c.openBridge(ctx, opID); err != nil {
		return snapshot, err
	}
	for {
		select {
		case <-ctx.Done():
			return snapshot, ctx.Err()
		case <-c.done:
			return snapshot, ErrConnClosed
		case raw := <-c.eventCh:
			op, _ := parseOpAndSession(raw)
			if op == bridgeOpQueueState && !c.BridgeState().Busy {
				return snapshot, ErrTurnUnavailable
			}
			// Older runtimes can send a live update before the snapshot.
			// Its position relative to the snapshot is unknowable. Retry
			// the observation before publishing any part of this operation.
			if op == bridgeOpEvent && decodeFrame(raw).OpID == opID {
				return snapshot, ErrResumePending
			}
			if op != bridgeOpConnected {
				continue
			}
			if json.Unmarshal(raw, &snapshot) != nil || snapshot.SessionID == "" || snapshot.Resumed == nil {
				return snapshot, ErrResumePending
			}
			if snapshot.ChatID != c.chatID {
				return snapshot, ErrTurnUnavailable
			}
			c.setConnected(snapshot.SessionID)
			return snapshot, nil
		}
	}
}

// Replay only frames owned by this operation, exactly as live readers receive them.
func (c *ACPClient) replayTurn(events []json.RawMessage, result *ChatResult, onEvent func(json.RawMessage)) bool {
	for _, raw := range events {
		f := decodeFrame(raw)
		if f.Op != bridgeOpEvent || f.OpID != result.OpID {
			continue
		}
		if onEvent != nil {
			onEvent(raw)
		}
		if c.applyFrame(f, result) {
			return true
		}
	}
	return false
}
