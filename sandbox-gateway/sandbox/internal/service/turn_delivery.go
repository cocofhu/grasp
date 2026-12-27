package service

import (
	"bytes"
	"encoding/json"
	"slices"
	"strings"

	"github.com/cocofhu/grasp/link"
)

func isCompletion(raw json.RawMessage) bool {
	if !bytes.Contains(raw, []byte(`"prompt_done"`)) {
		return false
	}
	var event struct{ Data struct{ Type string } }
	return json.Unmarshal(raw, &event) == nil && event.Data.Type == "prompt_done"
}

// A receipt check can adopt a completed operation at a newer lease. It
// cannot admit a prompt, fence a missing start or switch to another turn.
func (b *Bridge) CheckDelivery(op Operation, position int) bool {
	b.enqueueMu.Lock()
	defer b.enqueueMu.Unlock()
	if b.execution.OpID != op.OpID || !b.admittedOps[op.OpID] || position <= 0 {
		return false
	}
	b.evLog.mu.Lock()
	defer b.evLog.mu.Unlock()
	turn := b.evLog.turns[op.OpID]
	return turn != nil && turn.terminal == position && b.advanceExecution(op) == nil
}

// Delivery reports only the terminal source position on this stream. A
// reconnect can learn that a previous ACK succeeded even if the reply to
// that ACK was lost.
func (b *Bridge) Delivery(stream link.TurnReceipt) (link.TurnDelivery, bool) {
	b.enqueueMu.Lock()
	defer b.enqueueMu.Unlock()
	if b.execution != (Operation{OpID: stream.OpID, Epoch: stream.Epoch}) || !b.admittedOps[stream.OpID] {
		return link.TurnDelivery{}, false
	}
	b.evLog.mu.Lock()
	defer b.evLog.mu.Unlock()
	turn := b.evLog.turns[stream.OpID]
	if turn == nil || turn.terminal == 0 {
		return link.TurnDelivery{}, false
	}
	d := link.TurnDelivery{Op: link.TurnConfirm, OpID: stream.OpID, Epoch: stream.Epoch, Generation: stream.Generation,
		ChatID: stream.ChatID, Position: turn.terminal, ReplyID: turn.replyID}
	if turn.replyID != "" {
		d.Op = link.TurnReleased
	}
	return d, true
}

// Acknowledge releases both indexes of the immutable frames under the
// admission fence. Keep only the receipt and admission identity for retries.
func (b *Bridge) Acknowledge(stream link.TurnReceipt, ack link.TurnDelivery) bool {
	id, ok := strings.CutPrefix(ack.ReplyID, "reply:")
	if !ok || stream.Generation == "" || stream.ChatID != b.id || ack.Op != link.TurnAck || ack.Position <= 0 || link.TurnOperation(id) != ack.OpID ||
		ack.OpID != stream.OpID || ack.Epoch != stream.Epoch || ack.ChatID != stream.ChatID || ack.Generation != stream.Generation {
		return false
	}
	b.enqueueMu.Lock()
	defer b.enqueueMu.Unlock()
	if b.execution != (Operation{OpID: ack.OpID, Epoch: ack.Epoch}) || !b.admittedOps[ack.OpID] {
		return false
	}
	l := &b.evLog
	l.mu.Lock()
	defer l.mu.Unlock()
	turn := l.turns[ack.OpID]
	if turn == nil || turn.terminal != ack.Position {
		return false
	}
	if turn.replyID != "" {
		return turn.replyID == ack.ReplyID
	}
	turn.replyID, turn.frames = ack.ReplyID, nil
	l.pending--
	l.entries = slices.DeleteFunc(l.entries, func(e logEntry) bool { return e.op == ack.OpID })
	return true
}
