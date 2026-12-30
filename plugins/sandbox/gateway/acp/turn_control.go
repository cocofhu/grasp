package acp

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/url"
	"strconv"
	"time"

	"github.com/cocofhu/grasp/link"
	"github.com/cocofhu/grasp/plugins/storage/blob"
)

type workerKey struct{}
type compactKey struct{}

// CompactGeneration identifies the native session with prior history on the prepared worker.
// Zero also covers older bridges that only understand prompts.
func (c *ACPClient) CompactGeneration() uint64 { return c.compactGeneration.Load() }

func WithCompaction(ctx context.Context, generation uint64) context.Context {
	return context.WithValue(ctx, compactKey{}, generation)
}

func IsCompaction(ctx context.Context) bool {
	_, ok := ctx.Value(compactKey{}).(uint64)
	return ok
}

func WithWorkerGeneration(ctx context.Context, generation string) context.Context {
	return context.WithValue(ctx, workerKey{}, generation)
}

func (c *ACPClient) WorkerGeneration() string { return c.chatGeneration }

func (c *ACPClient) WithTurnDialer(dial func(context.Context, string) (net.Conn, error)) *ACPClient {
	c.dialTurn = dial
	return c
}

// ReusableBy requires a fresh binding on the same authorized sandbox
// launch. The Runner changes generation whenever the launch config changes.
func (c *ACPClient) ReusableBy(next *ACPClient) bool {
	return c != nil && next != nil && next.reuseOffered && c.released.Load() &&
		c.chatID == next.chatID && c.chatGeneration != "" && c.chatGeneration == next.chatGeneration &&
		c.runtimeBinding == next.runtimeBinding && c.IsConnected() && c.InFlightOpID() == ""
}

// StartTurn uses a fresh operation identity even on a released socket.
// Only the selected worker can acknowledge admission. From the first write
// onwards a lost response is reconciled by observing, never by resending.
func (c *ACPClient) StartTurn(ctx context.Context, text string, images []blob.PromptImage, onEvent func(json.RawMessage)) (*ChatResult, error) {
	e := currentExecution(ctx)
	gen, _ := ctx.Value(workerKey{}).(string)
	if e.id == "" || e.epoch <= 0 || gen == "" || c.chatGeneration != gen || (!c.IsConnected() && !c.released.Load()) {
		return nil, errors.New("turn has no matching prepared worker")
	}
	images, err := c.prepareImages(ctx, images)
	if err != nil {
		return nil, err
	}
	op := link.TurnOperation(e.id)
	msg := map[string]any{"op": link.TurnStart, "opId": op, "epoch": e.epoch, "text": text}
	if generation, ok := ctx.Value(compactKey{}).(uint64); ok {
		if generation == 0 || c.CompactGeneration() != generation || text != "" || len(images) != 0 {
			return nil, errors.New("compaction requires the prepared native session and no prompt")
		}
		delete(msg, "text")
		msg["compactGeneration"] = generation
	} else {
		attachImages(msg, images)
	}
	turnLimitFields(msg, ctx, c.agentIdle())
	if err := c.checkOrigin(ctx); err != nil {
		return nil, err
	}
	// An idle channel can expire after binding or while preparing images.
	// No write has been attempted, so opening the new operation is safe.
	reuse := c.released.Swap(false) && c.IsConnected()
	if !reuse {
		c.redial()
	}
	release := c.acquireReader()
	defer release()
	if reuse {
		c.drainEvents()
	} else if err = c.openTurn(ctx, link.TurnStartPath, op); err != nil {
		return nil, err
	}
	if check, ok := ctx.Value(dispatchCheckKey{}).(func() error); ok {
		if err = check(); err != nil {
			return nil, err
		}
	}
	if err = ctx.Err(); err != nil {
		return nil, err
	}
	if reuse {
		err = c.sendNextTurn(ctx, msg)
	} else {
		err = c.send(msg)
	}
	if err != nil {
		return nil, errors.Join(ErrResumePending, err)
	}
	return c.followTurn(ctx, op, false, onEvent)
}

func (c *ACPClient) openTurn(ctx context.Context, path, op string, receiptIDs ...string) error {
	uri := chatURL(path, c.chatID) + "&operation=" + op + "&epoch=" + strconv.FormatInt(currentExecution(ctx).epoch, 10)
	if path == link.TurnStartPath && c.reuseOffered {
		uri += "&reuse=" + link.TurnReuseV1
	}
	if path == link.TurnObservePath {
		uri += "&after=" + strconv.Itoa(streamFor(ctx).after)
	}
	if len(receiptIDs) > 0 {
		uri += "&" + url.Values{"receiptCallId": receiptIDs}.Encode()
	}
	return c.openOperation(ctx, uri, op)
}

func (c *ACPClient) openOperation(ctx context.Context, uri, op string) error {
	if c.dialTurn == nil || c.chatGeneration == "" || !ValidChatID(c.chatID) {
		return ErrResumePending
	}
	if err := c.checkOrigin(ctx); err != nil {
		return err
	}
	return c.openBridge(ctx, uri, func(ctx context.Context, _, _ string) (net.Conn, error) {
		return c.dialTurn(ctx, op)
	})
}

func (c *ACPClient) receipt(ctx context.Context, op string, observer bool) (bridgeSnapshot, error) {
	timer := time.NewTimer(30 * time.Second)
	defer timer.Stop()
	var s bridgeSnapshot
	s.After = -1
	var raw json.RawMessage
	select {
	case <-ctx.Done():
		return s, ErrResumePending
	case <-timer.C:
		return s, ErrResumePending
	case <-c.done:
		select {
		case raw = <-c.eventCh:
		default:
			return s, ErrResumePending
		}
	case raw = <-c.eventCh:
	}
	if json.Unmarshal(raw, &s) != nil || s.OpID != op || s.ChatID != c.chatID || s.Epoch != currentExecution(ctx).epoch || s.Generation != c.chatGeneration {
		return s, ErrResumePending
	}
	if observer && s.Op == link.TurnRetired && streamFor(ctx).after == 0 {
		return s, ErrTurnNotAdmitted
	}
	if s.After != streamFor(ctx).after || s.Op != link.TurnAccepted || s.SessionID == "" || s.Resumed == nil {
		return s, ErrResumePending
	}
	c.setConnected(s.SessionID)
	return s, nil
}
