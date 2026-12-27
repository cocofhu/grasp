package gateway

import (
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"
	"time"

	"github.com/gorilla/websocket"

	"github.com/cocofhu/grasp/link"
)

func TestAppliedIdleLimitOnWire(t *testing.T) {
	original := AgentIdleTimeout()
	defer SetAgentIdleTimeout(original)
	SetAgentIdleTimeout(7 * time.Minute)
	frames := make(chan map[string]any, 2)
	mux := http.NewServeMux()
	mux.HandleFunc("/api/login", func(w http.ResponseWriter, r *http.Request) {
		http.SetCookie(w, &http.Cookie{Name: "agentchat_session", Value: "test-session", Path: "/"})
	})
	mux.HandleFunc("PUT /api/chat-bindings/{chat}", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Grasp-Generation", "one")
		w.WriteHeader(http.StatusNoContent)
	})
	socket := func(w http.ResponseWriter, r *http.Request) {
		var up websocket.Upgrader
		conn, err := up.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		defer func() { _ = conn.Close() }()
		for {
			var msg map[string]any
			if conn.ReadJSON(&msg) != nil {
				return
			}
			switch msg["op"] {
			case "connect":
				_ = conn.WriteJSON(map[string]any{"op": "connected", "connectId": msg["connectId"], "sessionId": "s", "resumed": false})
			case link.TurnStart:
				if r.URL.Path != link.TurnStartPath {
					t.Error("misrouted turn")
					return
				}
				_ = conn.WriteJSON(map[string]any{
					"after": 0, "op": link.TurnAccepted, "opId": msg["opId"], "chatId": "chat-fixture",
					"epoch": msg["epoch"], "generation": "one", "sessionId": "s",
					"resumed": true, "running": map[string]any{"opId": msg["opId"]},
				})
				frames <- msg
				_ = conn.WriteJSON(map[string]any{"op": "event", "turnSeq": 1, "opId": msg["opId"], "data": map[string]any{"type": "prompt_done"}})
			}
		}
	}
	mux.HandleFunc("/ws", socket)
	mux.HandleFunc(link.TurnStartPath, socket)
	srv := httptest.NewServer(mux)
	defer srv.Close()
	sb := &Sandbox{Host: "127.0.0.1", Port: srv.Listener.Addr().(*net.TCPAddr).Port, Password: "fixture"}
	client := sb.ACP().WithChatID("chat-fixture").WithSession("/root/workspace", nil)
	client.WithTurnDialer(func(ctx context.Context, op string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, "tcp", srv.Listener.Addr().String())
	})
	ctx, cancel := context.WithTimeout(context.Background(), 6*time.Second)
	defer cancel()
	if err := client.BindChat(ctx, nil); err != nil {
		t.Fatal(err)
	}
	ctx = WithWorkerGeneration(ctx, client.WorkerGeneration())
	if err := client.Connect(ctx); err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	for i, limit := range []time.Duration{7 * time.Minute, 8 * time.Minute, 0} {
		SetAgentIdleTimeout(limit)
		if _, err := client.StartTurn(WithExecution(ctx, strconv.Itoa(i), int64(i+1)), "ping", nil, nil); err != nil {
			t.Fatal(err)
		}
		select {
		case msg := <-frames:
			if limit == 0 && msg["idleSec"] == nil {
				continue
			}
			if msg["idleSec"] != limit.Seconds() {
				t.Errorf("gateway=%s, chat.idleSec=%v, want %.0f", AgentIdleTimeout(), msg["idleSec"], limit.Seconds())
			}
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		}
	}
}
