package session

import (
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"github.com/gorilla/websocket"

	"github.com/cocofhu/grasp/link"
	conversationopsapi "github.com/cocofhu/grasp/plugins/agent-loop/execution/api"
	turnqueue "github.com/cocofhu/grasp/plugins/conversation/queue"
	"github.com/cocofhu/grasp/plugins/sandbox/gateway"
	"github.com/cocofhu/grasp/plugins/sandbox/gateway/sandboxtest"
)

func TestSteerDeliveredBeforeDisconnect(t *testing.T) {
	for _, live := range []bool{true, false} {
		name := "replay"
		if live {
			name = "live"
		}
		t.Run(name, func(t *testing.T) { checkSteerDisconnect(t, live) })
	}
}

func checkSteerDisconnect(t *testing.T, live bool) {
	original, _ := sandboxtest.ACPServer(t)
	defer original.Close()
	var chats, steers, observations atomic.Int32
	var delivered atomic.Value
	bridge := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/ws" && r.URL.Path != link.TurnStartPath && r.URL.Path != link.TurnObservePath {
			original.Config.Handler.ServeHTTP(w, r)
			return
		}
		up := websocket.Upgrader{}
		conn, err := up.Upgrade(w, r, nil)
		if err != nil {
			t.Error(err)
			return
		}
		defer func() { _ = conn.Close() }()
		if op := r.URL.Query().Get("operation"); r.URL.Path == link.TurnObservePath {
			observations.Add(1)
			done := map[string]any{"op": "event", "turnSeq": 3, "opId": op, "data": map[string]any{"type": "prompt_done", "stopReason": "end_turn"}}
			_ = conn.WriteJSON(sandboxtest.TurnSnapshot(r, []any{delivered.Load(), done}))
		}
		for {
			var msg map[string]any
			if conn.ReadJSON(&msg) != nil {
				return
			}
			switch msg["op"] {
			case link.TurnAck:
				msg["op"] = link.TurnReleased
				_ = conn.WriteJSON(msg)
			case "connect", "restart_agent":
				_ = conn.WriteJSON(map[string]any{"op": "connected", "connectId": msg["connectId"], "sessionId": "native", "resumed": false, "capabilities": map[string]bool{"steer": true}})
			case link.TurnStart:
				ack := sandboxtest.TurnSnapshot(r, nil)
				ack["capabilities"] = map[string]bool{"steer": true}
				_ = conn.WriteJSON(ack)
				_ = conn.WriteJSON(map[string]any{"op": "event", "turnSeq": 1, "opId": msg["opId"], "data": map[string]any{"type": "prompt_begin"}})
				if chats.Add(1) > 1 {
					_ = conn.WriteJSON(map[string]any{"op": "event", "turnSeq": 2, "opId": msg["opId"], "data": map[string]any{"type": "prompt_done", "stopReason": "end_turn"}})
				}
			case "steer":
				steers.Add(1)
				ev := map[string]any{"op": "event", "turnSeq": 2, "opId": msg["opId"], "data": map[string]any{"type": "user_steer", "steerId": msg["steerId"], "opId": msg["opId"], "text": msg["text"]}}
				delivered.Store(ev)
				if live {
					_ = conn.WriteJSON(ev)
				}
				return
			}
		}
	}))
	defer bridge.Close()
	s, row := readySourceAt(t, bridge.Listener.Addr().(*net.TCPAddr).Port)
	if _, err := s.SendWithReferences(row.ID, row.UserID, "first", nil, nil); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "chat", func() bool { return chats.Load() == 1 })
	input := conversationopsapi.TurnInput{Text: "second", ClientMessageID: "delivered-before-disconnect"}
	out, err := s.SubmitSteer(t.Context(), row.ID, row.UserID, input)
	waitFor(t, "drain", s.findQueue(row.ID).Idle)
	replay, retryErr := s.SubmitSteer(t.Context(), row.ID, row.UserID, input)
	msgs, readErr := s.Messages(row.ID, row.UserID)
	if err != nil || retryErr != nil || readErr != nil || out != turnqueue.SteerOutcomeJoined || replay != out || chats.Load() != 1 || steers.Load() != 1 || observations.Load() != 1 || len(msgs) != 2 {
		t.Fatalf("steer %q %v, retry %q %v, history %d %v, chats %d steers %d replay %d", out, err, replay, retryErr, len(msgs), readErr, chats.Load(), steers.Load(), observations.Load())
	}
}

func TestDisconnectWithoutDeliveryProofDoesNotEnqueue(t *testing.T) {
	chat := &steerChat{gateChat: newGateChat(true), err: gateway.ErrConnClosed}
	defer chat.release()
	s, id := startSteerConversation(t, chat)
	item := queueBehindRunningTurn(t, s, id, chat.gateChat)
	active, ok := s.findQueue(id).Active()
	if !ok {
		t.Fatal("no active item")
	}
	out, err := s.SteerQueued(t.Context(), id, "alice", item)
	if !errors.Is(err, turnqueue.ErrSteerUnconfirmed) || out != turnqueue.SteerOutcomeUnset {
		t.Fatalf("ambiguous delivery reported %q %v", out, err)
	}
	assertStoredSteerTarget(t, s, id, item, active.ID)
	chat.release()
	waitFor(t, "drain", s.findQueue(id).Idle)
	if len(chat.steered()) != 1 || len(chat.snapshot()) != 1 {
		t.Fatal("input repeated after unconfirmed delivery")
	}
}
