package service

import (
	"bytes"
	"encoding/json"
	"time"

	"github.com/gorilla/websocket"

	"github.com/cocofhu/grasp/link"
)

// WriteActionSnapshot reads a particular admitted execution without advancing
// its epoch or registering another controller. Normal observers receive only
// recent turns. A receipt lookup needs the retained events of this operation.
func (b *Bridge) WriteActionSnapshot(conn *websocket.Conn, receipt link.TurnReceipt, calls []string) {
	op := Operation{OpID: receipt.OpID, Epoch: receipt.Epoch}
	if !b.controls(op) {
		return
	}
	p := b.Session()
	if p == nil {
		return
	}
	b.mu.Lock()
	resumed := b.sess == p && b.sessHistory
	b.mu.Unlock()
	events := actionEvents(b.evLog.snapshot(), op.OpID, calls)
	_ = conn.SetWriteDeadline(time.Now().Add(5 * time.Second))
	_ = conn.WriteJSON(struct {
		link.TurnReceipt
		SessionID string            `json:"sessionId"`
		Resumed   bool              `json:"resumed"`
		Events    []json.RawMessage `json:"eventLog"`
	}{receipt, p.SessionID(), resumed, events})
}

func actionEvents(log []json.RawMessage, op string, calls []string) []json.RawMessage {
	ids := make(map[string]bool, len(calls))
	for _, id := range calls {
		if id != "" {
			ids[id] = true
		}
	}
	var events []json.RawMessage
	for _, raw := range log {
		if !bytes.Contains(raw, []byte(op)) {
			continue
		}
		var frame struct {
			Op, OpID string
			Data     struct {
				Type   string
				Update struct {
					ToolCallID string `json:"toolCallId"`
					CallID     string `json:"callId"`
					Status     string `json:"status"`
				} `json:"update"`
			} `json:"data"`
		}
		if json.Unmarshal(raw, &frame) != nil || frame.Op != "event" || frame.OpID != op || frame.Data.Type != "session_update" {
			continue
		}
		u := frame.Data.Update
		if (ids[u.ToolCallID] || ids[u.CallID]) && (u.Status == "completed" || u.Status == "failed") {
			events = append(events, raw)
		}
	}
	return events
}
