package acp

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/cocofhu/grasp/link"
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

type turnReadyKey struct{}

// WithTurnReady reports capability only after a live operation has been
// accepted and its controls installed. Completed replays never become ready.
func WithTurnReady(ctx context.Context, ready func(bool)) context.Context {
	return context.WithValue(ctx, turnReadyKey{}, ready)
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

var ErrTurnNotAdmitted = errors.New("the original worker fenced this operation before admission")

type operationRef struct {
	OpID string `json:"opId"`
}

type bridgeSnapshot struct {
	Resumed *bool `json:"resumed"`
	link.TurnReceipt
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

// ResumeTurn adopts only the original generation. A failed open or a
// snapshot without this turn cannot establish that execution has stopped.
func (c *ACPClient) ResumeTurn(ctx context.Context, turnID string, onEvent func(json.RawMessage)) (*ChatResult, error) {
	e := currentExecution(ctx)
	if turnID == "" || e.id != turnID || e.epoch <= 0 || c.IsConnected() {
		return nil, ErrResumePending
	}
	generation, _ := ctx.Value(workerKey{}).(string)
	if generation == "" {
		return nil, ErrResumePending
	}
	op := link.TurnOperation(turnID)
	// The last contiguous frame may have committed just before takeover.
	// Reconstruct that result even if its Worker no longer exists.
	stream := streamFor(ctx)
	if stream.after > 0 && FinalPosition(turnID, stream.prefix) == stream.after {
		result := &ChatResult{OpID: op}
		if err := (&orderedTurn{turnStream: stream}).restore(c, result); err != nil {
			return nil, err
		}
		if result.doneSeen {
			return c.finishTurn(result)
		}
	}
	c.chatGeneration = generation
	release := c.acquireReader()
	defer release()
	if err := c.openTurn(ctx, link.TurnObservePath, op); err != nil {
		if errors.Is(err, ErrWorkerLost) {
			return nil, err
		}
		return nil, errors.Join(ErrResumePending, err)
	}
	return c.followTurn(ctx, op, true, onEvent)
}

func (c *ACPClient) followTurn(ctx context.Context, opID string, observer bool, onEvent func(json.RawMessage)) (*ChatResult, error) {
	e := currentExecution(ctx)
	snapshot, err := c.receipt(ctx, opID, observer)
	if err != nil {
		return nil, err
	}
	result := &ChatResult{OpID: opID}
	order := &orderedTurn{turnStream: streamFor(ctx)}
	if err := order.restore(c, result); err != nil {
		return nil, err
	}
	if result.doneSeen {
		return c.finishTurn(result)
	}
	for _, raw := range snapshot.Events {
		done, err := order.accept(c, result, decodeFrame(raw), raw, onEvent)
		if err != nil {
			return nil, err
		}
		if done {
			return c.finishTurn(result)
		}
	}
	if !snapshot.active(opID) {
		return nil, ErrResumePending
	}
	// Publish the cancellation target only after the snapshot confirms it.
	defer c.trackOperation(opID, e.epoch)()
	if ctx.Value(cancelOnResumeKey{}) == true {
		if !order.cancel(c, result, onEvent) {
			return nil, ErrResumePending
		}
		return result, context.Canceled
	}
	if ready, ok := ctx.Value(turnReadyKey{}).(func(bool)); ok && ctx.Err() == nil {
		ready(c.SupportsSteer())
	}
	result, err = c.readTurn(ctx, result, c.agentIdle(), onEvent, order)
	if c.BridgeState().Desynced || errors.Is(err, ErrConnClosed) || ctx.Err() == nil && result != nil && result.Interrupted && result.StopReason == ACPStopUnset {
		return nil, ErrResumePending
	}
	return result, err
}
