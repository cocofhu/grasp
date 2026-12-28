package session

import (
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/gorilla/websocket"

	"github.com/cocofhu/grasp/link"
	messageapi "github.com/cocofhu/grasp/plugins/conversation/records/api/message"
	"github.com/cocofhu/grasp/plugins/sandbox/gateway"
	"github.com/cocofhu/grasp/plugins/sandbox/gateway/sandboxtest"
)

func TestHandoffReconnectsAfterFirstDispatch(t *testing.T) {
	for _, partial := range []bool{false, true} {
		name := "begin"
		if partial {
			name = "partial"
		}
		t.Run(name, func(t *testing.T) { checkHandoffReconnect(t, partial) })
	}
}

func checkHandoffReconnect(t *testing.T, partial bool) {
	var sends, observers atomic.Int32
	var opID, chatID atomic.Value
	frames := []map[string]any{{"type": "prompt_begin"}}
	if partial {
		frames = append(frames, map[string]any{"type": "session_update", "update": map[string]any{
			"sessionUpdate": "agent_message_chunk", "content": map[string]any{"type": "text", "text": "fin"}}})
	}
	original, _ := sandboxtest.ACPServerStream(t, func(msg []byte) {
		var chat struct {
			OpID string `json:"opId"`
		}
		if err := json.Unmarshal(msg, &chat); err != nil {
			t.Error(err)
		}
		sends.Add(1)
		opID.Store(chat.OpID)
	}, true, frames...)
	t.Cleanup(original.Close)
	proceed := make(chan struct{})
	release := sync.OnceFunc(func() { close(proceed) })
	defer release()
	bridge := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != link.TurnObservePath || opID.Load() == nil {
			if r.URL.Path == "/ws" {
				chatID.Store(r.URL.Query().Get("chat"))
			}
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
		if r.URL.Query().Get("chat") != chatID.Load() {
			t.Error("observer changed chat")
		}
		observers.Add(1)
		<-proceed
		id := opID.Load().(string)
		events := []any{
			map[string]any{"op": "event", "opId": id, "data": frames[0]},
			conversationChunk(id, "agent_message_chunk", "fin"),
			conversationChunk(id, "agent_message_chunk", "ished"),
			map[string]any{"op": "event", "opId": id, "data": map[string]any{"type": "prompt_done", "stopReason": "end_turn"}},
		}
		if err := conn.WriteJSON(sandboxtest.TurnSnapshot(r, sandboxtest.TurnEvents(events...))); err != nil {
			t.Error(err)
		}
		sandboxtest.ReleaseTurn(t, conn, r)
		if _, raw, err := conn.ReadMessage(); err == nil {
			t.Errorf("observer wrote to agent: %s", raw)
		}
	}))
	t.Cleanup(bridge.Close)
	s, source := readySourceAt(t, bridge.Listener.Addr().(*net.TCPAddr).Port)
	setGrants(t, s, "send_message")
	target := runWorkspaceTool(t, s.firstTurnFixture, source, map[string]any{"agentName": source.AgentName, "prompt": "review"})
	id := target.TargetSessionID
	defer func() {
		if c := s.env.SessionClient(id); c != nil {
			c.Close()
		}
	}()
	waitFor(t, "reconnect or premature settlement", func() bool { return observers.Load() > 0 || s.findQueue(id).Idle() })
	if n, active := pendingTurnCount(t, s, id); n != 1 || active != 1 {
		t.Fatalf("lost operation while disconnected: %d/%d", n, active)
	}
	release()
	waitFor(t, "recovered reply", s.findQueue(id).Idle)
	rows, err := s.Messages(id, source.UserID)
	if err != nil || len(rows) != 2 || rows[1].Status != messageapi.ConversationMessageStatusOK || rows[1].Content != "finished" || rows[1].TurnID != rows[0].ID || opID.Load() != gateway.TurnOperation(rows[0].ID) {
		t.Fatalf("recovered transcript: %+v, %v", rows, err)
	}
	if sends.Load() != 1 || observers.Load() != 1 {
		t.Fatalf("dispatched %d, reconnected %d", sends.Load(), observers.Load())
	}
	assertSettledHandoffRows(t, s.db, 1, 1)
}
