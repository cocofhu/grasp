package acp

import (
	"context"
	"encoding/json"
	"errors"
	"time"
)

type turnIDKey struct{}
type cancelOnResumeKey struct{}

// WithCancelOnResume retries a saved cancellation only after the gateway
// proves that the named operation is still active on this conversation.
func WithCancelOnResume(ctx context.Context) context.Context {
	return context.WithValue(ctx, cancelOnResumeKey{}, true)
}

// WithTurnID carries the durable message identity on the authenticated bridge,
// separately from the text and attachments sent to the model.
func WithTurnID(ctx context.Context, id string) context.Context {
	return context.WithValue(ctx, turnIDKey{}, id)
}

// ErrResumePending reports loss of the observer, not loss of the operation.
var ErrResumePending = errors.New("sandbox operation is still being recovered")

var ErrTurnUnavailable = errors.New("the sandbox no longer has this chat operation")

type operationRef struct {
	OpID string `json:"opId"`
}

type bridgeSnapshot struct {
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
	if c.chatID == "" || turnID == "" || c.IsConnected() {
		return nil, ErrTurnUnavailable
	}
	release := c.acquireReader()
	defer release()
	snapshot, err := c.observeChat(ctx)
	if err != nil {
		return nil, err
	}
	opID := "g-" + turnID
	result := &ChatResult{OpID: opID, language: c.language}
	if c.replayTurn(snapshot.Events, result, onEvent) {
		return c.finishTurn(result)
	}
	if !snapshot.active(opID) {
		return nil, ErrTurnUnavailable
	}
	// Publish the cancellation target only after the snapshot confirms it.
	defer c.trackOperation(opID)()
	if ctx.Value(cancelOnResumeKey{}) == true {
		if !c.CancelTurnAndWait(opID, cancelAckWait) {
			return nil, ErrResumePending
		}
		return result, context.Canceled
	}
	result, err = c.readTurn(ctx, result, c.agentIdle(), onEvent, nil)
	if c.BridgeState().Desynced {
		return nil, ErrResumePending
	}
	return result, err
}

func (c *ACPClient) observeChat(ctx context.Context) (bridgeSnapshot, error) {
	var snapshot bridgeSnapshot
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	if err := c.openBridge(ctx); err != nil {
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
			if op != bridgeOpConnected {
				continue
			}
			if json.Unmarshal(raw, &snapshot) != nil || snapshot.SessionID == "" {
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

// The gateway stores bare event data between prompt boundaries. Older
// frames can lack an operation ID, so only replay after an exact begin
// marker in this chat. Never take a nearby response for a missing turn.
func (c *ACPClient) replayTurn(events []json.RawMessage, result *ChatResult, onEvent func(json.RawMessage)) bool {
	match := false
	for _, raw := range events {
		f := decodeFrame(raw)
		if f.ev.Type == bridgeEventPromptBegin {
			match = f.ev.OpID == result.OpID
		}
		if !match || f.Op != bridgeOpEvent || (f.OpID != "" && f.OpID != result.OpID) {
			continue
		}
		if onEvent != nil {
			event, err := json.Marshal(map[string]any{"op": bridgeOpEvent, "opId": result.OpID, "data": f.Data})
			if err == nil {
				onEvent(event)
			}
		}
		if c.applyFrame(f, result) {
			return true
		}
	}
	return false
}
