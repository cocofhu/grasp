package acp

import (
	"bytes"
	"context"
	"encoding/json"
	"maps"
	"slices"

	"github.com/cocofhu/grasp/link"
	messageapi "github.com/cocofhu/grasp/plugins/conversation/records/api/message"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/turn"
)

// ActionFrame extracts delivery evidence and terminal tool results from the
// original operation. In particular, several providers close unfinished tools
// with a bare failed update on exit. That is not a business receipt.
func ActionFrame(raw json.RawMessage, op string) (turn.Action, json.RawMessage) {
	if !bytes.Contains(raw, []byte("tool")) {
		return turn.Action{}, nil
	}
	f := decodeFrame(raw)
	if f.Op != bridgeOpEvent || f.OpID != op || f.ev.Type != bridgeEventSessionUpdate {
		return turn.Action{}, nil
	}
	kind, fields := normalizeSessionUpdate(f.ev.Update)
	if !isToolKind(kind) {
		return turn.Action{}, nil
	}
	id := stringField(fields, "toolCallId", "tool_call_id", "callId", "id")
	if id == "" {
		return turn.Action{}, nil
	}
	call := turn.Action{CallID: id}
	status := messageapi.ToolCallStatus(stringField(fields, "status", "state"))
	switch status {
	case messageapi.ToolCallStatusInProgress, messageapi.ToolCallStatusRunning:
		// Only the adapter's structured dispatch marker identifies a write.
		// Titles, argument strings and arbitrary shell commands are opaque.
		switch action := turn.ActionKind(stringField(fields, "externalAction")); action {
		case turn.ActionSend, turn.ActionPublish, turn.ActionHandoff, turn.ActionWrite:
			call.Kind = action
		}
	case messageapi.ToolCallStatusCompleted, messageapi.ToolCallStatusFailed:
		if output := receiptOutput(fields, status); output != nil {
			return call, toolFrame(op, call, acpUpdateToolCallUpdate, status, output, raw)
		}
	default:
	}
	return call, nil
}

func receiptOutput(fields map[string]any, status messageapi.ToolCallStatus) json.RawMessage {
	output := rawField(fields, "rawOutput", "raw_output", "result", "output")
	if status == messageapi.ToolCallStatusCompleted && len(output) == 0 {
		output = rawField(fields, "content")
	}
	switch string(output) {
	case "", "{}", "[]", `""`:
		return nil
	}
	return output
}

// ActionStart omits display titles and arguments, which can contain credentials.
func ActionStart(op string, call turn.Action, source json.RawMessage) json.RawMessage {
	return toolFrame(op, call, acpUpdateToolCall, messageapi.ToolCallStatusInProgress, nil, source)
}

func toolFrame(op string, call turn.Action, kind ACPSessionUpdate, status messageapi.ToolCallStatus, output, source json.RawMessage) json.RawMessage {
	update := map[string]any{"sessionUpdate": kind, "toolCallId": call.CallID, "status": status}
	if call.Kind != turn.ActionNone {
		update["externalAction"] = call.Kind
	}
	if len(output) > 0 {
		update["rawOutput"] = output
	}
	// Keep the worker position on projected frames. Dropping it would turn a
	// committed action into a second, unsequenced local notification.
	var envelope struct{ TurnSeq int }
	frame := map[string]any{"op": bridgeOpEvent, "opId": op, "data": map[string]any{"type": bridgeEventSessionUpdate, "update": update}}
	if json.Unmarshal(source, &envelope) == nil && envelope.TurnSeq > 0 {
		frame["turnSeq"] = envelope.TurnSeq
	}
	b, _ := json.Marshal(frame)
	return b
}

// ActionReceiptAt keeps the first result on retries at the same position.
// A later notification must advance the source cursor without updating the
// tool a second time. An empty session update has no user-visible content.
func ActionReceiptAt(op string, first, notification json.RawMessage) json.RawMessage {
	var saved, incoming struct{ TurnSeq int }
	if json.Unmarshal(notification, &incoming) != nil || incoming.TurnSeq <= 0 {
		return first
	}
	if len(first) > 0 && json.Unmarshal(first, &saved) == nil && saved.TurnSeq == incoming.TurnSeq {
		return first
	}
	b, _ := json.Marshal(map[string]any{"op": bridgeOpEvent, "opId": op, "turnSeq": incoming.TurnSeq, "data": map[string]any{"type": bridgeEventSessionUpdate}})
	return b
}

// ActionReceipts reads one authenticated snapshot on a separate client. It
// never sends a start, a prompt, a cancel or a provider request. A late tool
// reply may follow prompt_done, so inspect the entire operation log.
func (c *ACPClient) ActionReceipts(ctx context.Context, ids map[string]bool) (map[string]json.RawMessage, error) {
	e := currentExecution(ctx)
	gen, _ := ctx.Value(workerKey{}).(string)
	if len(ids) == 0 || gen == "" || e.id == "" || e.epoch <= 0 || c.IsConnected() {
		return nil, ErrResumePending
	}
	release := c.acquireReader()
	defer release()
	c.chatGeneration = gen
	op := link.TurnOperation(e.id)
	if err := c.openTurn(ctx, link.TurnObservePath, op, slices.Sorted(maps.Keys(ids))...); err != nil {
		return nil, err
	}
	defer c.Close()
	snapshot, err := c.receipt(ctx, op, true)
	if err != nil {
		return nil, err
	}
	results := make(map[string]json.RawMessage)
	for _, raw := range snapshot.Events {
		call, receipt := ActionFrame(raw, op)
		if ids[call.CallID] && receipt != nil && results[call.CallID] == nil {
			results[call.CallID] = receipt
		}
	}
	return results, nil
}
