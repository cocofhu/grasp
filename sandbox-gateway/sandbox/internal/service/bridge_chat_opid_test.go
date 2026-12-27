package service

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"backend/internal/provider"

	"github.com/gorilla/websocket"

	"github.com/cocofhu/grasp/link"
)

// blockingSess blocks every Prompt until its turn ctx is cancelled.
type blockingSess struct {
	stubSess
	prompts atomic.Int32
}

// refusingSess emits the provider's done boundary before Prompt returns, as
// the ACP transport does. The bridge's refusal explanation follows it.
type refusingSess struct {
	stubSess
	emit func(json.RawMessage)
}

func (s *refusingSess) Prompt(context.Context, string, []provider.PromptImage) (provider.TurnResult, error) {
	s.emit(json.RawMessage(`{"type":"prompt_done","stopReason":"refusal"}`))
	return provider.TurnResult{StopReason: "refusal"}, nil
}

func (s *blockingSess) Prompt(ctx context.Context, _ string, _ []provider.PromptImage) (provider.TurnResult, error) {
	s.prompts.Add(1)
	<-ctx.Done()
	return provider.TurnResult{}, ctx.Err()
}

func newTestBridge(sess provider.Session) *Bridge {
	b := NewBridge()
	b.sess = sess
	b.agentCtx = context.Background()
	return b
}

// dialBridge consumes the initial snapshot so tests only see later broadcasts.
func dialBridge(t *testing.T, b *Bridge) *websocket.Conn {
	t.Helper()
	c := dialBridgeSocket(t, b)
	if b.Session() != nil {
		_ = c.SetReadDeadline(time.Now().Add(3 * time.Second))
		var first wsFrame
		if err := c.ReadJSON(&first); err != nil || first.Op != "connected" {
			t.Fatalf("expected connected before live frames, got %q: %v", first.Op, err)
		}
	}
	return c
}

func dialBridgeSocket(t *testing.T, b *Bridge) *websocket.Conn {
	t.Helper()
	up := websocket.Upgrader{}
	done := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c, err := up.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		b.RegisterClient(c)
		<-done
	}))
	t.Cleanup(func() { close(done); srv.Close() })
	c, _, err := websocket.DefaultDialer.Dial("ws"+strings.TrimPrefix(srv.URL, "http"), nil)
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	t.Cleanup(func() { _ = c.Close() })
	deadline := time.Now().Add(2 * time.Second)
	for {
		b.mu.Lock()
		n := len(b.clients)
		b.mu.Unlock()
		if n > 0 {
			return c
		}
		if time.Now().After(deadline) {
			t.Fatal("client never registered")
		}
		time.Sleep(5 * time.Millisecond)
	}
}

type wsFrame struct {
	Op      string          `json:"op"`
	OpID    string          `json:"opId"`
	Status  string          `json:"status"`
	Message string          `json:"message"`
	Data    json.RawMessage `json:"data"`
}

// readUntil reads frames until match returns true.
func readUntil(t *testing.T, c *websocket.Conn, match func(wsFrame) bool) wsFrame {
	t.Helper()
	_ = c.SetReadDeadline(time.Now().Add(3 * time.Second))
	for {
		_, raw, err := c.ReadMessage()
		if err != nil {
			t.Fatalf("read: %v", err)
		}
		var f wsFrame
		if json.Unmarshal(raw, &f) == nil && match(f) {
			return f
		}
	}
}

func dataType(f wsFrame) string {
	var d struct {
		Type string `json:"type"`
	}
	_ = json.Unmarshal(f.Data, &d)
	return d.Type
}

// waitIdle waits until no turn runs and none is queued. The queue is read
// first: the pump holds turnMu from popping a prompt until its turn is active.
func waitIdle(t *testing.T, b *Bridge) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for {
		b.queueMu.Lock()
		queued := len(b.promptQueue)
		b.queueMu.Unlock()
		if queued == 0 && b.activeOpID() == "" {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("still busy: turn %q, %d queued", b.activeOpID(), queued)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

type updatingSession struct {
	stubSess
	update func()
}

func (s *updatingSession) Info() provider.AgentInfo {
	s.update()
	return s.stubSess.Info()
}

func TestSubscribeDeliversSnapshotBeforeLiveEvents(t *testing.T) {
	sess := &updatingSession{stubSess: stubSess{id: "active"}}
	b := newTestBridge(sess)
	id := link.TurnOperation("prompt")
	b.activeTurn = &promptTurn{opID: id, userText: "ask"}
	send := func(text string) {
		b.Broadcast(eventEnvelope(map[string]string{"type": "session_update", "text": text}, id))
	}
	send("A")
	// Force a broadcast while the new observer is collecting metadata.
	// Publishing the socket before that point would put B before connected.
	sess.update = func() { send("B") }
	c := dialBridgeSocket(t, b)
	send("C")
	b.Broadcast(eventEnvelope(map[string]string{"type": "prompt_done"}, id))

	_ = c.SetReadDeadline(time.Now().Add(3 * time.Second))
	var snapshot struct {
		Op       string
		Running  struct{ OpID string }
		EventLog []wsFrame
	}
	if err := c.ReadJSON(&snapshot); err != nil || snapshot.Op != "connected" || snapshot.Running.OpID != id {
		t.Fatalf("first frame = %+v: %v", snapshot, err)
	}
	events := snapshot.EventLog
	for {
		var f wsFrame
		if err := c.ReadJSON(&f); err != nil {
			t.Fatal(err)
		}
		events = append(events, f)
		if dataType(f) == "prompt_done" {
			break
		}
	}
	if len(events) != 4 {
		t.Fatalf("expected three updates and completion, got %+v", events)
	}
	for i, want := range []string{"A", "B", "C"} {
		var update struct{ Text string }
		if f := events[i]; f.OpID != id || json.Unmarshal(f.Data, &update) != nil || update.Text != want {
			t.Fatalf("update %d = %+v, want %q", i, f, want)
		}
	}
}

func TestEventLogRetainsOperationAcrossProviderUpdates(t *testing.T) {
	b := NewBridge()
	for _, id := range []string{"first", "second"} {
		b.Broadcast(eventEnvelope(map[string]string{"type": "prompt_begin", "text": "same"}, id))
		b.Broadcast(eventEnvelope(map[string]string{"type": "session_update"}, id))
		b.Broadcast(eventEnvelope(map[string]string{"type": "prompt_done"}, id))
		b.BroadcastQueueState()
	}
	recent, total, more := b.EventLogRecentTurns(1)
	earlier, before := b.EventLogTurnsBefore(1, 1)
	if total != 2 || !more || before {
		t.Fatalf("unexpected event history boundaries: %d %t %t", total, more, before)
	}
	for id, events := range map[string][]json.RawMessage{"first": earlier, "second": recent} {
		if len(events) != 3 {
			t.Fatalf("events for %s = %d", id, len(events))
		}
		for i, want := range []string{"prompt_begin", "session_update", "prompt_done"} {
			var frame wsFrame
			if err := json.Unmarshal(events[i], &frame); err != nil || frame.Op != "event" || frame.OpID != id || dataType(frame) != want {
				t.Fatalf("turn %s event %d: %s", id, i, events[i])
			}
		}
	}
}

func TestPromptBeginCarriesOpID(t *testing.T) {
	sess := &blockingSess{stubSess: stubSess{id: "s1"}}
	b := newTestBridge(sess)
	c := dialBridge(t, b)

	if err := b.ChatWithLimits("hello", Operation{OpID: "op-A"}, "chat", nil, 0, 0); err != nil {
		t.Fatalf("chat: %v", err)
	}
	f := readUntil(t, c, func(f wsFrame) bool { return f.Op == "event" && dataType(f) == "prompt_begin" })
	if f.OpID != "op-A" {
		t.Fatalf("prompt_begin envelope opId=%q want op-A", f.OpID)
	}
	if got := b.activeOpID(); got != "op-A" {
		t.Fatalf("activeOpID=%q want op-A", got)
	}
	b.CancelPromptOp(Operation{OpID: "op-A"})
	waitIdle(t, b)
}

func TestRefusalErrorCarriesCompletedTurnOpID(t *testing.T) {
	sess := &refusingSess{stubSess: stubSess{id: "refused"}}
	b := newTestBridge(sess)
	sess.emit = func(raw json.RawMessage) {
		b.Broadcast(eventEnvelope(raw, b.touchActiveTurn(raw)))
	}
	c := dialBridge(t, b)
	if err := b.ChatWithLimits("hello", Operation{OpID: "refused-op"}, "chat", nil, 0, 0); err != nil {
		t.Fatal(err)
	}
	done := readUntil(t, c, func(f wsFrame) bool { return f.Op == "event" && dataType(f) == "prompt_done" })
	if done.OpID != "refused-op" {
		t.Fatalf("done opId=%q", done.OpID)
	}
	late := readUntil(t, c, func(f wsFrame) bool { return f.Op == "error" })
	if late.OpID != done.OpID {
		t.Fatalf("late refusal error lost its completed turn: opId=%q want %q", late.OpID, done.OpID)
	}
	waitIdle(t, b)
}

func TestCancelPromptOpRemovesOnlyQueuedItem(t *testing.T) {
	sess := &blockingSess{stubSess: stubSess{id: "s1"}}
	b := newTestBridge(sess)
	c := dialBridge(t, b)

	for _, id := range []string{"op-A", "op-B", "op-C"} {
		if err := b.ChatWithLimits("msg "+id, Operation{OpID: id}, "chat", nil, 0, 0); err != nil {
			t.Fatalf("chat %s: %v", id, err)
		}
	}
	if got := b.CancelPromptOp(Operation{OpID: "op-B"}); got != CancelAckRemoved {
		t.Fatalf("cancel queued status=%q want %q", got, CancelAckRemoved)
	}
	ack := readUntil(t, c, func(f wsFrame) bool { return f.Op == "cancel_ack" })
	if ack.OpID != "op-B" || ack.Status != CancelAckRemoved {
		t.Fatalf("ack=%+v", ack)
	}
	if b.activeOpID() != "op-A" {
		t.Fatalf("active turn changed: %q", b.activeOpID())
	}
	if waiting, _, entries := b.PromptQueueInfo(); waiting != 1 || entries[0].OpID != "op-C" {
		t.Fatalf("queue after remove: %d %+v", waiting, entries)
	}
	if got := b.CancelPromptOp(Operation{OpID: "op-missing"}); got != CancelAckUnknown {
		t.Fatalf("cancel unknown status=%q", got)
	}
}

func TestCancelPromptOpActiveKeepsQueue(t *testing.T) {
	sess := &blockingSess{stubSess: stubSess{id: "s1"}}
	b := newTestBridge(sess)
	c := dialBridge(t, b)

	_ = b.ChatWithLimits("first", Operation{OpID: "op-A"}, "chat", nil, 0, 0)
	_ = b.ChatWithLimits("second", Operation{OpID: "op-B"}, "chat", nil, 0, 0)
	if got := b.CancelPromptOp(Operation{OpID: "op-A"}); got != CancelAckCancelling {
		t.Fatalf("cancel active status=%q", got)
	}
	// blockingSess returns no stop reason, so the bridge synthesizes prompt_done for op-A.
	done := readUntil(t, c, func(f wsFrame) bool { return f.Op == "event" && dataType(f) == "prompt_done" })
	if done.OpID != "op-A" {
		t.Fatalf("prompt_done envelope opId=%q want op-A", done.OpID)
	}
	// The queued op-B must start next instead of being dropped.
	begin := readUntil(t, c, func(f wsFrame) bool { return f.Op == "event" && dataType(f) == "prompt_begin" && f.OpID == "op-B" })
	if begin.OpID != "op-B" {
		t.Fatalf("next begin=%+v", begin)
	}
	b.CancelPromptOp(Operation{OpID: "op-B"})
	waitIdle(t, b)
}
