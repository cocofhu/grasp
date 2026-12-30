package service

import (
	"bytes"
	"encoding/json"
	"fmt"
	"log"
	"time"

	"backend/internal/logging"
	"backend/internal/provider"

	"github.com/gorilla/websocket"

	"github.com/cocofhu/grasp/link"
)

func (b *Bridge) Broadcast(v any) {
	payload, err := json.Marshal(v)
	if err != nil {
		log.Printf("bridge %s: serializing a broadcast failed: %v", b.AgentLogPrefix(), err)
		return
	}
	payload = b.stampUsageEvent(payload)

	var header struct{ Op, OpID string }
	record := json.Unmarshal(payload, &header) == nil && header.Op == "event"
	deadline := time.Now().Add(10 * time.Second)

	// Commit the exact envelope and choose its live recipients together.
	// A new subscriber sees this frame in either its snapshot or its socket.
	b.mu.Lock()
	if record {
		payload = b.evLog.append(payload, header.OpID)
	}
	list := make([]*wsClient, 0, len(b.clients))
	for _, wc := range b.clients {
		if !record || wc.turnID == "" || wc.turnID == header.OpID {
			list = append(list, wc)
		}
	}
	b.mu.Unlock()

	for _, wc := range list {
		if err := wc.writeMessage(websocket.TextMessage, payload, deadline); err != nil {
			log.Printf("bridge %s: broadcasting to a client failed (removing the connection): %v", b.AgentLogPrefix(), err)
			logging.WarnErr(wc.conn.Close(), "ws close after broadcast failure", map[string]any{
				"agent": b.AgentLogPrefix(),
			})
			b.unregisterClientLocked(wc.conn)
		}
	}
}

// Persist the operation identity and original measurement time in the event
// log as well as the live envelope, so restart replay can account exactly once.
func (b *Bridge) stampUsageEvent(payload []byte) []byte {
	if !bytes.Contains(payload, []byte(`"prompt_done"`)) {
		return payload
	}
	var envelope map[string]json.RawMessage
	if json.Unmarshal(payload, &envelope) != nil || string(envelope["op"]) != `"event"` {
		return payload
	}
	var event map[string]json.RawMessage
	if json.Unmarshal(envelope["data"], &event) != nil || string(event["type"]) != `"prompt_done"` {
		return payload
	}
	if len(envelope["opId"]) > 0 {
		event["opId"] = envelope["opId"]
	}
	if len(event["reportedAt"]) == 0 {
		event["reportedAt"], _ = json.Marshal(time.Now().UTC())
	}
	b.turnMu.Lock()
	var carried map[string]provider.TokenUsage
	if b.activeTurn != nil && string(envelope["opId"]) == fmt.Sprintf("%q", b.activeTurn.opID) {
		carried = b.activeTurn.carriedUsage
		if b.activeTurn.continued.Load() && (b.activeTurn.carriedPartial || len(carried) == 0 || len(event["usage"]) == 0 || string(event["usage"]) == "null") {
			event["usagePartial"] = json.RawMessage("true")
		}
	}
	if len(carried) > 0 {
		usage := map[string]provider.TokenUsage{}
		_ = json.Unmarshal(event["usage"], &usage)
		if usage == nil {
			usage = map[string]provider.TokenUsage{}
		}
		for model, u := range carried {
			v := usage[model]
			v.InputTokens += u.InputTokens
			v.OutputTokens += u.OutputTokens
			v.CacheReadTokens += u.CacheReadTokens
			v.CacheWriteTokens += u.CacheWriteTokens
			usage[model] = v
		}
		event["usage"], _ = json.Marshal(usage)
	}
	b.turnMu.Unlock()
	envelope["data"], _ = json.Marshal(event)
	stamped, err := json.Marshal(envelope)
	if err != nil {
		return payload
	}
	return stamped
}

// unregisterClientLocked 从 clients 移除 c（持 b.mu）。
func (b *Bridge) unregisterClientLocked(c *websocket.Conn) {
	b.mu.Lock()
	delete(b.clients, c)
	b.mu.Unlock()
}

// RegisterClient takes a snapshot at the boundary between replay and live
// events. Only this socket's write lock spans serialization and network I/O.
func (b *Bridge) RegisterClient(c *websocket.Conn) bool {
	return b.register(c, nil)
}

// RegisterTurn publishes the receipt and snapshot under the same write lock.
// A fast completion appears either here or on the subsequent live stream.
func (b *Bridge) RegisterTurn(c *websocket.Conn, receipt link.TurnReceipt) bool {
	return b.register(c, &receipt)
}

func (b *Bridge) register(c *websocket.Conn, receipt *link.TurnReceipt) bool {
	wc := &wsClient{conn: c}
	if receipt != nil {
		wc.turnID = receipt.OpID
	}
	wc.mu.Lock()
	defer wc.mu.Unlock()

	for {
		// Provider metadata and queue state can acquire other locks. Read
		// them first and retry if the session changed under us.
		p := b.Session()
		var state map[string]any
		if p != nil {
			state = b.connectedState(p)
		}

		b.mu.Lock()
		if b.closed {
			b.mu.Unlock()
			logging.WarnErr(c.Close(), "ws close on deleted chat", nil)
			return false
		}
		if b.sessionLocked() != p {
			b.mu.Unlock()
			continue
		}
		if p == nil && receipt != nil {
			b.mu.Unlock()
			return false
		}
		b.clients[c] = wc
		if p == nil {
			b.mu.Unlock()
			return true
		}
		var snapshot []json.RawMessage
		if receipt == nil {
			snapshot = b.evLog.snapshot()
		} else {
			var ok bool
			snapshot, ok = b.evLog.suffix(receipt.OpID, receipt.After)
			if !ok {
				delete(b.clients, c)
				b.mu.Unlock()
				return false
			}
		}
		b.mu.Unlock()

		payload := state
		if receipt == nil {
			payload = withRecentEvents(state, snapshot)
		} else {
			payload["after"] = receipt.After
			payload["eventLog"] = snapshot
			payload["op"] = receipt.Op
			payload["opId"] = receipt.OpID
			payload["epoch"] = receipt.Epoch
			payload["generation"] = receipt.Generation
		}
		if err := wc.writeJSONLocked(payload, time.Now().Add(10*time.Second)); err != nil {
			b.UnregisterClient(c)
			log.Printf("bridge %s: syncing connected failed: %v", b.AgentLogPrefix(), err)
			logging.WarnErr(c.Close(), "ws close after sync failure", nil)
			return false
		}
		return true
	}
}

// ReleaseClient makes the acknowledgement the final frame for this
// registration. A queued broadcast holding the old client cannot race
// the next receipt or write to the new registration's socket.
func (b *Bridge) ReleaseClient(c *websocket.Conn, ack link.TurnDelivery) error {
	b.mu.Lock()
	wc := b.clients[c]
	delete(b.clients, c)
	b.mu.Unlock()
	if wc == nil {
		return fmt.Errorf("websocket not registered")
	}
	wc.mu.Lock()
	defer wc.mu.Unlock()
	err := wc.writeJSONLocked(ack, time.Now().Add(5*time.Second))
	wc.retired = true
	return err
}

func (b *Bridge) UnregisterClient(c *websocket.Conn) {
	b.unregisterClientLocked(c)
}

// WriteTextWS 向单个客户端发送文本帧（与 Broadcast 共用该连接的 wsClient 写锁）。
func (b *Bridge) WriteTextWS(c *websocket.Conn, payload []byte) error {
	b.mu.Lock()
	wc := b.clients[c]
	b.mu.Unlock()
	if wc == nil {
		return fmt.Errorf("websocket not registered")
	}
	return wc.writeMessage(websocket.TextMessage, payload, time.Now().Add(10*time.Second))
}

// WriteJSONWS 向单个客户端发送 JSON（与 Broadcast 共用该连接的 wsClient 写锁）。
func (b *Bridge) WriteJSONWS(c *websocket.Conn, v any) error {
	b.mu.Lock()
	wc := b.clients[c]
	b.mu.Unlock()
	if wc == nil {
		return fmt.Errorf("websocket not registered")
	}
	return wc.writeJSON(v, time.Now().Add(10*time.Second))
}
