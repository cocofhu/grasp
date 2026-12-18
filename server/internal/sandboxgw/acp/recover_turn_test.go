package acp

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"testing"
	"time"

	"github.com/gorilla/websocket"
)

func TestResumeTurnUsesOnlyOwnedOperation(t *testing.T) {
	for _, tc := range []struct {
		name, chat, turn       string
		completed, unavailable bool
	}{
		{"live", "chat", "saved", false, false},
		{"finished while disconnected", "chat", "saved", true, false},
		{"another conversation", "other", "saved", true, true},
		{"unrelated input", "chat", "missing", false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			events := []any{
				map[string]string{"type": "prompt_begin", "opId": "g-prior"},
				chunkFrame("prior")["data"], doneFrame()["data"],
				map[string]string{"type": "prompt_begin", "opId": "g-saved"},
				chunkFrame("before")["data"],
			}
			snapshot := map[string]any{"op": "connected", "sessionId": "native", "chatId": tc.chat}
			var live []map[string]any
			if tc.completed {
				events = append(events, chunkFrame(" after")["data"], doneFrame()["data"])
			} else {
				snapshot["running"] = map[string]string{"opId": "g-saved"}
				live = []map[string]any{tagged(chunkFrame("ignored"), "g-unrelated"), tagged(chunkFrame(" after"), "g-saved"), tagged(doneFrame(), "g-saved")}
			}
			snapshot["eventLog"] = events
			client := observerFixture(t, snapshot, live)
			ctx, cancel := context.WithTimeout(t.Context(), 4*time.Second)
			defer cancel()
			var frames []json.RawMessage
			result, err := client.ResumeTurn(ctx, tc.turn, func(raw json.RawMessage) { frames = append(frames, raw) })
			if tc.unavailable {
				if !errors.Is(err, ErrTurnUnavailable) || result != nil || len(frames) != 0 {
					t.Fatalf("unexpected operation %v, err %v, frames %d", result, err, len(frames))
				}
				return
			}
			if err != nil || result.OpID != "g-saved" || result.Narration != "before after" || len(frames) != 4 {
				t.Fatalf("resume result %v, err %v, frames %s", result, err, frames)
			}
		})
	}
}

func observerFixture(t *testing.T, snapshot map[string]any, live []map[string]any) *ACPClient {
	t.Helper()
	done := make(chan struct{})
	host, port := desktopBridge(t, func(w http.ResponseWriter, r *http.Request) {
		defer close(done)
		if r.URL.Query().Get("chat") != "chat" {
			t.Error("missing conversation binding")
			http.NotFound(w, r)
			return
		}
		upgrader := websocket.Upgrader{}
		conn, err := upgrader.Upgrade(w, r, nil)
		if err != nil {
			t.Error(err)
			return
		}
		defer func() { _ = conn.Close() }()
		if err := conn.WriteJSON(snapshot); err != nil {
			t.Error(err)
			return
		}
		for _, frame := range live {
			_ = conn.WriteJSON(frame)
		}
		if _, raw, err := conn.ReadMessage(); err == nil {
			t.Errorf("observer sent an operation: %s", raw)
		}
	})
	client := NewACPClient(host, port).WithPassword("fixture").WithChatID("chat")
	t.Cleanup(func() {
		client.Close()
		select {
		case <-done:
		case <-time.After(2 * time.Second):
			t.Error("observer did not exit")
		}
	})
	return client
}

func TestStoredTurnSetsOperationID(t *testing.T) {
	host, port := wsServer(t, func(conn *websocket.Conn, op string, msg map[string]any) {
		switch op {
		case "connect":
			_ = conn.WriteJSON(map[string]any{"op": "connected", "sessionId": "s"})
		case "chat":
			if msg["opId"] != "g-input" || msg["content"] != "actual text" {
				t.Errorf("unexpected prompt %v", msg)
			}
			_ = conn.WriteJSON(tagged(doneFrame(), "g-input"))
		}
	})
	client := connectAndClient(t, host, port)
	result, err := client.ChatStructured(WithTurnID(t.Context(), "input"), "actual text", nil)
	if err != nil || result.OpID != "g-input" {
		t.Fatalf("result=%+v err=%v", result, err)
	}
}
