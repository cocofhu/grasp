package session

import (
	"net"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/gorilla/websocket"

	"github.com/cocofhu/grasp/link"
	conversationopsapi "github.com/cocofhu/grasp/plugins/agent-loop/execution/api"
	messageapi "github.com/cocofhu/grasp/plugins/conversation/records/api/message"
	"github.com/cocofhu/grasp/plugins/sandbox/gateway"
	"github.com/cocofhu/grasp/plugins/sandbox/gateway/sandboxtest"
)

// A replacement can reject the connection or answer with its own empty
// snapshot. Neither establishes what happened on the original worker.
func TestTurnReceiptHoldsHeadAcrossReplacement(t *testing.T) {
	origin, _ := sandboxtest.ACPServer(t)
	t.Cleanup(origin.Close)
	var starts, observes atomic.Int32
	var first atomic.Value
	proceed := make(chan struct{})
	release := sync.OnceFunc(func() { close(proceed) })
	defer release()
	bridge := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path := r.URL.Path
		start := path == link.TurnStartPath && starts.Add(1) == 1
		if !start && path != link.TurnObservePath {
			origin.Config.Handler.ServeHTTP(w, r)
			return
		}
		op := r.URL.Query().Get("operation")
		if r.Header.Get("X-Grasp-Generation") != "fixture-"+r.URL.Query().Get("chat") {
			t.Error("lost original generation")
		}
		if !start && observes.Add(1) == 1 {
			w.WriteHeader(http.StatusConflict)
			return
		}
		up := websocket.Upgrader{}
		conn, err := up.Upgrade(w, r, nil)
		if err != nil {
			t.Error(err)
			return
		}
		defer func() { _ = conn.Close() }()
		if start {
			var msg struct{ Op, OpID string }
			if conn.ReadJSON(&msg) != nil || msg.Op != link.TurnStart || msg.OpID != op {
				t.Error("unexpected start")
			}
			first.Store(op)
			return // Lost admission response.
		}
		if first.Load() != op {
			t.Error("observer changed operation")
		}
		if observes.Load() == 2 {
			reply := sandboxtest.TurnSnapshot(r, nil)
			reply["op"], reply["generation"] = link.TurnRetired, "empty-worker"
			_ = conn.WriteJSON(reply)
			return
		}
		<-proceed
		events := []any{
			conversationChunk(op, "agent_message_chunk", "original"),
			map[string]any{"op": "event", "opId": op, "data": map[string]any{"type": "prompt_done", "stopReason": "end_turn"}},
		}
		if err := conn.WriteJSON(sandboxtest.TurnSnapshot(r, sandboxtest.TurnEvents(events...))); err != nil {
			t.Error(err)
		}
		sandboxtest.ReleaseTurn(t, conn, r)
	}))
	t.Cleanup(bridge.Close)
	s, row := readySourceAt(t, bridge.Listener.Addr().(*net.TCPAddr).Port)
	enqueue := func(text string) string {
		t.Helper()
		receipt, err := s.QueueTurn(row.ID, row.UserID, conversationopsapi.TurnInput{ClientMessageID: text, Text: text})
		if err != nil {
			t.Fatal(err)
		}
		return gateway.TurnOperation(receipt.UserMsgID)
	}
	id := enqueue("first")
	enqueue("second")
	waitFor(t, "original observer or premature dispatch", func() bool { return observes.Load() >= 3 || starts.Load() > 1 })
	if n, active := pendingTurnCount(t, s, row.ID); n != 2 || active != 1 || first.Load() != id || starts.Load() != 1 {
		t.Fatalf("pending=%d active=%d starts=%d", n, active, starts.Load())
	}
	release()
	waitFor(t, "both turns", s.findQueue(row.ID).Idle)
	rows, err := s.Messages(row.ID, row.UserID)
	if err != nil || len(rows) != 4 || rows[1].Content != "original" || rows[1].Status != messageapi.ConversationMessageStatusOK || rows[3].Content != "hi" || starts.Load() != 2 {
		t.Fatalf("rows=%d starts=%d err=%v", len(rows), starts.Load(), err)
	}
}
