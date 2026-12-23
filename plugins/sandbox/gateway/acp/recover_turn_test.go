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
				map[string]any{"op": "event", "opId": "g-prior", "data": map[string]any{"type": "prompt_begin"}},
				tagged(chunkFrame("prior"), "g-prior"), tagged(doneFrame(), "g-prior"),
				map[string]any{"op": "event", "opId": "g-saved", "data": map[string]any{"type": "prompt_begin"}},
				untagged(chunkFrame("unowned")), tagged(chunkFrame("unrelated"), "g-other"), tagged(chunkFrame("before"), "g-saved"),
			}
			snapshot := map[string]any{"op": "connected", "sessionId": "native", "resumed": true, "chatId": tc.chat}
			var live []map[string]any
			if tc.completed {
				events = append(events, tagged(chunkFrame(" after"), "g-saved"), tagged(doneFrame(), "g-saved"))
			} else {
				snapshot["running"] = map[string]string{"opId": "g-saved"}
				live = []map[string]any{tagged(chunkFrame("ignored"), "g-unrelated"), tagged(chunkFrame(" after"), "g-saved"), tagged(doneFrame(), "g-saved")}
			}
			snapshot["eventLog"] = events
			client := observerFixture(t, snapshot, live)
			ctx, cancel := context.WithTimeout(t.Context(), 4*time.Second)
			defer cancel()
			var frames []json.RawMessage
			result, err := client.ResumeTurn(WithExecution(ctx, tc.turn, 3), tc.turn, func(raw json.RawMessage) { frames = append(frames, raw) })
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

func TestResumeTurnRetriesAmbiguousSnapshot(t *testing.T) {
	for _, early := range []string{"g-saved", "g-unrelated"} {
		t.Run(early, func(t *testing.T) {
			// An older runtime can emit B after capturing A but before
			// writing the snapshot. Accepting the suffix would return AC.
			snapshot := map[string]any{
				"op": "connected", "chatId": "chat", "sessionId": "native", "resumed": true,
				"running":  map[string]string{"opId": "g-saved"},
				"eventLog": []any{tagged(chunkFrame("A"), "g-saved")},
			}
			client := observerFixture(t, tagged(chunkFrame("B"), early), []map[string]any{
				snapshot, tagged(chunkFrame("C"), "g-saved"), tagged(doneFrame(), "g-saved"),
			})
			ctx, cancel := context.WithTimeout(t.Context(), 4*time.Second)
			defer cancel()
			var published int
			result, err := client.ResumeTurn(WithExecution(ctx, "saved", 3), "saved", func(json.RawMessage) { published++ })
			if early == "g-saved" {
				if !errors.Is(err, ErrResumePending) || result != nil || published != 0 {
					t.Fatalf("accepted ambiguous replay: result=%+v err=%v published=%d", result, err, published)
				}
			} else if err != nil || result == nil || result.Narration != "AC" || published != 3 {
				t.Fatalf("unrelated operation disrupted replay: result=%+v err=%v published=%d", result, err, published)
			}
		})
	}
}

func observerFixture(t *testing.T, snapshot map[string]any, live []map[string]any) *ACPClient {
	t.Helper()
	done := make(chan struct{})
	host, port := desktopBridge(t, func(w http.ResponseWriter, r *http.Request) {
		defer close(done)
		if r.URL.Query().Get("chat") != "chat" || r.URL.Query().Get("epoch") != "3" {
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
			_ = conn.WriteJSON(connectedFrame(msg, "s"))
		case "chat":
			if msg["epoch"] != float64(11) || msg["opId"] != "g-input" || msg["text"] != "actual text" {
				t.Errorf("unexpected prompt %v", msg)
			}
			_ = conn.WriteJSON(tagged(doneFrame(), "g-input"))
		}
	})
	client := connectAndClient(t, host, port)
	result, err := client.ChatStructured(WithExecution(t.Context(), "input", 11), "actual text", nil)
	if err != nil || result.OpID != "g-input" {
		t.Fatalf("result=%+v err=%v", result, err)
	}
}

func TestRecoveredTurnCancelsOnlyAfterSnapshot(t *testing.T) {
	connected, snapshot := make(chan struct{}), make(chan struct{})
	received := make(chan map[string]any, 1)
	host, port := desktopBridge(t, func(w http.ResponseWriter, r *http.Request) {
		conn, err := (&websocket.Upgrader{}).Upgrade(w, r, nil)
		if err != nil {
			t.Error(err)
			return
		}
		defer func() { _ = conn.Close() }()
		close(connected)
		<-snapshot
		_ = conn.WriteJSON(map[string]any{"op": "connected", "chatId": "chat", "sessionId": "native", "resumed": true, "running": map[string]string{"opId": "g-saved"}})
		var frame map[string]any
		if err := conn.ReadJSON(&frame); err != nil {
			t.Error(err)
			return
		}
		received <- frame
		_ = conn.WriteJSON(tagged(doneFrame(), "g-saved"))
	})
	client := NewACPClient(host, port).WithPassword("fixture").WithChatID("chat")
	defer client.Close()
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	result := make(chan error, 1)
	go func() { _, err := client.ResumeTurn(WithExecution(ctx, "saved", 5), "saved", nil); result <- err }()
	select {
	case <-connected:
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	if client.InFlightOpID() != "" {
		t.Error("operation exposed before snapshot")
	}
	close(snapshot)
	for client.InFlightOpID() != "g-saved" {
		select {
		case err := <-result:
			t.Fatalf("resume returned early: %v", err)
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		case <-time.After(time.Millisecond):
		}
	}
	cancel()
	select {
	case frame := <-received:
		if frame["epoch"] != float64(5) || frame["op"] != "cancel" || frame["opId"] != "g-saved" {
			t.Fatalf("cancel frame: %v", frame)
		}
	case <-time.After(time.Second * 3):
		t.Fatal("no targeted cancel")
	}
	if err := <-result; !errors.Is(err, context.Canceled) {
		t.Fatalf("cancellation: %v", err)
	}
}

func TestReplaySavedCancelAfterReconnect(t *testing.T) {
	frame := make(chan map[string]any, 1)
	host, port := desktopBridge(t, func(w http.ResponseWriter, r *http.Request) {
		conn, err := (&websocket.Upgrader{}).Upgrade(w, r, nil)
		if err != nil {
			t.Error(err)
			return
		}
		defer func() { _ = conn.Close() }()
		_ = conn.WriteJSON(map[string]any{"op": "connected", "chatId": "chat", "sessionId": "native", "resumed": true, "running": map[string]string{"opId": "g-saved"}})
		var raw map[string]any
		if err := conn.ReadJSON(&raw); err != nil {
			t.Error(err)
			return
		}
		frame <- raw
		_ = conn.WriteJSON(tagged(doneFrame(), "g-saved"))
		_, _, _ = conn.ReadMessage()
	})
	client := NewACPClient(host, port).WithPassword("fixture").WithChatID("chat")
	defer client.Close()
	ctx, cancel := context.WithTimeout(t.Context(), 4*time.Second)
	defer cancel()
	if _, err := client.ResumeTurn(WithCancelOnResume(WithExecution(ctx, "saved", 5)), "saved", nil); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancellation: %v", err)
	}
	if raw := <-frame; raw["op"] != "cancel" || raw["opId"] != "g-saved" {
		t.Fatalf("wrong frame: %v", raw)
	}
}

func TestCancelDrainsBeforeDisconnect(t *testing.T) {
	for _, tc := range []struct {
		name      string
		final     string
		confirmed bool
	}{
		{"target finished", "g-saved", true},
		{"unrelated completion", "g-other", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := NewACPClient("", 0)
			for _, f := range []any{tagged(chunkFrame("last"), "g-saved"), tagged(doneFrame(), tc.final)} {
				raw, err := json.Marshal(f)
				if err != nil {
					t.Fatal(err)
				}
				c.eventCh <- raw
			}
			close(c.done)
			var seen []string
			got := c.waitCancelConfirmation("g-saved", time.Second, func(raw json.RawMessage) {
				seen = append(seen, c.decode(raw).OpID)
			})
			if got != tc.confirmed || len(seen) != 2 || seen[0] != "g-saved" || seen[1] != tc.final {
				t.Fatalf("confirmation %v after frames %v", got, seen)
			}
		})
	}
}
