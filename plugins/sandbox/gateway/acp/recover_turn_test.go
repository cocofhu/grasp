package acp

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"strconv"
	"testing"
	"time"

	"github.com/gorilla/websocket"

	"github.com/cocofhu/grasp/link"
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
			events := []map[string]any{
				map[string]any{"op": "event", "opId": link.TurnOperation("prior"), "data": map[string]any{"type": "prompt_begin"}},
				tagged(chunkFrame("prior"), link.TurnOperation("prior")), tagged(doneFrame(), link.TurnOperation("prior")),
				map[string]any{"op": "event", "opId": link.TurnOperation("saved"), "data": map[string]any{"type": "prompt_begin"}},
				untagged(chunkFrame("unowned")), tagged(chunkFrame("unrelated"), link.TurnOperation("other")), tagged(chunkFrame("before"), link.TurnOperation("saved")),
			}
			snapshot := map[string]any{"op": "connected", "sessionId": "native", "resumed": true, "chatId": tc.chat}
			var live []map[string]any
			if tc.completed {
				events = append(events, tagged(chunkFrame(" after"), link.TurnOperation("saved")), tagged(doneFrame(), link.TurnOperation("saved")))
			} else {
				snapshot["running"] = map[string]string{"opId": link.TurnOperation("saved")}
				live = []map[string]any{tagged(chunkFrame("ignored"), link.TurnOperation("unrelated")), tagged(chunkFrame(" after"), link.TurnOperation("saved")), tagged(doneFrame(), link.TurnOperation("saved"))}
			}
			numberOperationFrames(link.TurnOperation("saved"), events, live)
			snapshot["eventLog"] = events
			client := observerFixture(t, snapshot, live)
			ctx, cancel := context.WithTimeout(t.Context(), 4*time.Second)
			defer cancel()
			var frames []json.RawMessage
			result, err := client.ResumeTurn(WithExecution(WithWorkerGeneration(ctx, "bound"), tc.turn, 3), tc.turn, func(raw json.RawMessage) { frames = append(frames, raw) })
			if tc.unavailable {
				if !errors.Is(err, ErrResumePending) || result != nil || len(frames) != 0 {
					t.Fatalf("unexpected operation %v, err %v, frames %d", result, err, len(frames))
				}
				return
			}
			if err != nil || result.OpID != link.TurnOperation("saved") || result.Narration != "before after" || len(frames) != 4 {
				t.Fatalf("resume result %v, err %v, frames %s", result, err, frames)
			}
		})
	}
}

func numberOperationFrames(op string, parts ...[]map[string]any) {
	var seq int
	for _, events := range parts {
		for _, event := range events {
			if event["opId"] == op {
				seq++
				event["turnSeq"] = seq
			}
		}
	}
}

func TestResumeTurnRetriesAmbiguousSnapshot(t *testing.T) {
	for _, early := range []string{link.TurnOperation("saved"), link.TurnOperation("unrelated")} {
		t.Run(early, func(t *testing.T) {
			// The first frame must acknowledge the exact operation.
			snapshot := map[string]any{
				"op": "connected", "chatId": "chat", "sessionId": "native", "resumed": true,
				"running":  map[string]string{"opId": link.TurnOperation("saved")},
				"eventLog": []any{tagged(chunkFrame("A"), link.TurnOperation("saved"))},
			}
			client := observerFixture(t, tagged(chunkFrame("B"), early), []map[string]any{
				snapshot, tagged(chunkFrame("C"), link.TurnOperation("saved")), tagged(doneFrame(), link.TurnOperation("saved")),
			})
			ctx, cancel := context.WithTimeout(t.Context(), 4*time.Second)
			defer cancel()
			var published int
			result, err := client.ResumeTurn(WithExecution(WithWorkerGeneration(ctx, "bound"), "saved", 3), "saved", func(json.RawMessage) { published++ })
			if !errors.Is(err, ErrResumePending) || result != nil || published != 0 {
				t.Fatal("published before authenticated receipt")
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
		if snapshot["op"] == "connected" {
			receiptFields(r, snapshot)
		}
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
	client := testTurnClient(host, port)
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

func testTurnClient(host string, port int) *ACPClient {
	c := NewACPClient(host, port).WithPassword("fixture").WithChatID("chat")
	c.chatGeneration = "bound"
	return c.WithTurnDialer(func(ctx context.Context, id string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, "tcp", net.JoinHostPort(host, strconv.Itoa(port)))
	})
}

func receiptFields(r *http.Request, s map[string]any) {
	epoch, _ := strconv.ParseInt(r.URL.Query().Get("epoch"), 10, 64)
	s["op"] = link.TurnAccepted
	s["after"], _ = strconv.Atoi(r.URL.Query().Get("after"))
	s["epoch"] = epoch
	s["opId"] = r.URL.Query().Get("operation")
	s["generation"] = r.Header.Get("X-Grasp-Generation")
}

func runningReceipt(r *http.Request) map[string]any {
	s := map[string]any{"chatId": "chat", "sessionId": "native", "resumed": true, "running": map[string]string{"opId": r.URL.Query().Get("operation")}}
	receiptFields(r, s)
	return s
}

func turnReceiptHandler(t *testing.T, op, missing string) http.HandlerFunc {
	t.Helper()
	return func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != link.TurnStartPath || r.URL.Query().Get("operation") != op || r.Header.Get("X-Grasp-Generation") != "bound" {
			t.Error("wrong turn route")
		}
		conn, err := testUpgrader.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		defer func() { _ = conn.Close() }()
		var msg map[string]any
		if conn.ReadJSON(&msg) != nil || msg["op"] != link.TurnStart || msg["epoch"] != float64(11) || msg["opId"] != op || msg["text"] != "actual text" {
			t.Error("incorrect dispatch")
		}
		if missing == "lost" {
			return
		}
		ack := runningReceipt(r)
		if missing != "" {
			delete(ack, missing)
		}
		_ = conn.WriteJSON(ack)
		_ = conn.WriteJSON(firstDone(op))
	}
}

func TestStoredTurnSetsOperationID(t *testing.T) {
	op := link.TurnOperation("input")
	for _, bad := range []string{"", "generation", "opId", "epoch", "chatId", "op", "after", "lost"} {
		t.Run("wrong-"+bad, func(t *testing.T) {
			host, port := desktopBridge(t, turnReceiptHandler(t, op, bad))
			client := testTurnClient(host, port)
			defer client.Close()
			client.setConnected("native")
			ctx := WithExecution(WithWorkerGeneration(t.Context(), "bound"), "input", 11)
			result, err := client.StartTurn(ctx, "actual text", nil, nil)
			if bad != "" {
				if !errors.Is(err, ErrResumePending) || result != nil {
					t.Fatalf("wrong receipt accepted: %v", err)
				}
				return
			}
			if err != nil || result == nil || result.OpID != op {
				t.Fatalf("result=%+v err=%v", result, err)
			}
		})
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
		_ = conn.WriteJSON(runningReceipt(r))
		var frame map[string]any
		if err := conn.ReadJSON(&frame); err != nil {
			t.Error(err)
			return
		}
		received <- frame
		_ = conn.WriteJSON(firstDone(link.TurnOperation("saved")))
	})
	client := testTurnClient(host, port)
	defer client.Close()
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	result := make(chan error, 1)
	go func() {
		_, err := client.ResumeTurn(WithExecution(WithWorkerGeneration(ctx, "bound"), "saved", 5), "saved", nil)
		result <- err
	}()
	select {
	case <-connected:
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	if client.InFlightOpID() != "" {
		t.Error("operation exposed before snapshot")
	}
	close(snapshot)
	for client.InFlightOpID() != link.TurnOperation("saved") {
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
		if frame["epoch"] != float64(5) || frame["op"] != "cancel" || frame["opId"] != link.TurnOperation("saved") {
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
		_ = conn.WriteJSON(runningReceipt(r))
		var raw map[string]any
		if err := conn.ReadJSON(&raw); err != nil {
			t.Error(err)
			return
		}
		frame <- raw
		_ = conn.WriteJSON(firstDone(link.TurnOperation("saved")))
		_, _, _ = conn.ReadMessage()
	})
	client := testTurnClient(host, port)
	defer client.Close()
	ctx, cancel := context.WithTimeout(t.Context(), 4*time.Second)
	defer cancel()
	if _, err := client.ResumeTurn(WithCancelOnResume(WithExecution(WithWorkerGeneration(ctx, "bound"), "saved", 5)), "saved", nil); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancellation: %v", err)
	}
	if raw := <-frame; raw["op"] != "cancel" || raw["opId"] != link.TurnOperation("saved") {
		t.Fatalf("wrong frame: %v", raw)
	}
}

func TestCancelDrainsBeforeDisconnect(t *testing.T) {
	for _, tc := range []struct {
		name      string
		final     string
		confirmed bool
	}{
		{"target finished", link.TurnOperation("saved"), true},
		{"unrelated completion", link.TurnOperation("other"), false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := NewACPClient("", 0)
			for _, f := range []any{tagged(chunkFrame("last"), link.TurnOperation("saved")), tagged(doneFrame(), tc.final)} {
				raw, err := json.Marshal(f)
				if err != nil {
					t.Fatal(err)
				}
				c.eventCh <- raw
			}
			close(c.done)
			var seen []string
			got := c.waitCancelConfirmation(link.TurnOperation("saved"), time.Second, func(raw json.RawMessage) {
				seen = append(seen, c.decode(raw).OpID)
			})
			if got != tc.confirmed || len(seen) != 2 || seen[0] != link.TurnOperation("saved") || seen[1] != tc.final {
				t.Fatalf("confirmation %v after frames %v", got, seen)
			}
		})
	}
}

func TestDisconnectCannotConfirmCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(WithExecution(t.Context(), "head", 1))
	cancel()
	partial := &ChatResult{OpID: link.TurnOperation("head"), Narration: "partial"}
	if result, err := disconnectedTurn(ctx, partial); result != nil || !errors.Is(err, ErrResumePending) {
		t.Fatalf("lost cancellation settled: %+v %v", result, err)
	}
}

func firstDone(op string) map[string]any {
	f := tagged(doneFrame(), op)
	f["turnSeq"] = 1
	return f
}
