package acp

import (
	"context"
	"encoding/json"
	"slices"
	"strconv"
	"time"

	"github.com/cocofhu/grasp/link"
)

// FinalPosition uses the original completion, even when the archive folds
// adjacent text frames or appends a late external-action receipt.
func FinalPosition(turnID string, events []json.RawMessage) int {
	op := link.TurnOperation(turnID)
	for _, raw := range slices.Backward(events) {
		f := decodeFrame(raw)
		if f.Op == bridgeOpEvent && f.OpID == op && f.ev.Type == bridgeEventPromptDone {
			return f.TurnSeq
		}
	}
	return 0
}

// ConfirmTurn uses the admitted socket or a fresh, receipt-only observation.
// No provider input, history replay or platform credential travels on a check.
func (c *ACPClient) ConfirmTurn(ctx context.Context, replyID string, position int) error {
	e := currentExecution(ctx)
	gen, _ := ctx.Value(workerKey{}).(string)
	if e.id == "" || e.epoch <= 0 || gen == "" || replyID != "reply:"+e.id || position <= 0 {
		return ErrResumePending
	}
	ack := link.TurnDelivery{Op: link.TurnAck, OpID: link.TurnOperation(e.id), Epoch: e.epoch, ChatID: c.chatID,
		Generation: gen, Position: position, ReplyID: replyID}
	release := c.acquireReader()
	defer release()
	if c.chatGeneration == "" {
		c.chatGeneration = gen
		uri := chatURL(link.TurnObservePath, c.chatID) + "&operation=" + ack.OpID + "&epoch=" + strconv.FormatInt(e.epoch, 10) +
			"&after=" + strconv.Itoa(position) + "&final=1"
		if err := c.openOperation(ctx, uri, ack.OpID); err != nil {
			return err
		}
		defer c.Close()
	} else {
		if gen != c.chatGeneration || !c.IsConnected() {
			return ErrResumePending
		}
		if err := c.sendDelivery(ctx, ack); err != nil {
			return err
		}
	}
	return c.awaitRelease(ctx, ack)
}

func (c *ACPClient) sendDelivery(ctx context.Context, ack link.TurnDelivery) error {
	if check, ok := ctx.Value(dispatchCheckKey{}).(func() error); ok {
		if err := check(); err != nil {
			return err
		}
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.conn == nil || ctx.Err() != nil {
		return ErrResumePending
	}
	deadline := time.Now().Add(5 * time.Second)
	if limit, ok := ctx.Deadline(); ok && limit.Before(deadline) {
		deadline = limit
	}
	if err := c.conn.SetWriteDeadline(deadline); err != nil {
		return err
	}
	defer func() { _ = c.conn.SetWriteDeadline(time.Time{}) }()
	return c.conn.WriteJSON(ack)
}

func (c *ACPClient) awaitRelease(ctx context.Context, ack link.TurnDelivery) error {
	released, reminder := ack, ack
	released.Op = link.TurnReleased
	reminder.Op, reminder.ReplyID = link.TurnConfirm, ""
	for {
		var raw json.RawMessage
		select {
		case <-ctx.Done():
			return ctx.Err()
		case raw = <-c.eventCh:
		case <-c.done:
			select {
			case raw = <-c.eventCh:
			default:
				return ErrResumePending
			}
		}
		var d link.TurnDelivery
		if json.Unmarshal(raw, &d) != nil {
			return ErrResumePending
		}
		switch d {
		case released:
			c.released.Store(c.reuseAccepted.Load())
			return nil
		case reminder:
			if err := c.sendDelivery(ctx, ack); err != nil {
				return err
			}
		default:
			if d.Op == link.TurnConfirm || d.Op == link.TurnReleased {
				return ErrResumePending
			}
		}
	}
}
