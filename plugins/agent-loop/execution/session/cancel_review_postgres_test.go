package session

import (
	"net/http"
	"net/http/httptest"
	"slices"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/google/uuid"
	"github.com/gorilla/websocket"

	"github.com/cocofhu/grasp/link"
	conversationopsapi "github.com/cocofhu/grasp/plugins/agent-loop/execution/api"
	conversationapi "github.com/cocofhu/grasp/plugins/conversation/records/api"
	messageapi "github.com/cocofhu/grasp/plugins/conversation/records/api/message"
	conversationturn "github.com/cocofhu/grasp/plugins/conversation/records/api/turn"
	"github.com/cocofhu/grasp/plugins/sandbox/gateway"
	"github.com/cocofhu/grasp/plugins/sandbox/gateway/sandboxtest"
)

// A still goes through the external-action fixture, including the lost POST,
// takeover and receipt lookup. Hold the next real Worker socket open on B.
type reviewedWorker struct {
	t        *testing.T
	started  chan string
	release  chan struct{}
	cancels  atomic.Int32
	mu       sync.Mutex
	released []string
}

func (w *reviewedWorker) serve(rw http.ResponseWriter, r *http.Request) {
	up := websocket.Upgrader{}
	conn, err := up.Upgrade(rw, r, nil)
	if err != nil {
		return
	}
	defer func() { _ = conn.Close() }()
	var start struct{ Op, OpID string }
	if conn.ReadJSON(&start) != nil || start.Op != link.TurnStart || start.OpID != r.URL.Query().Get("operation") ||
		conn.WriteJSON(sandboxtest.TurnSnapshot(r, nil)) != nil {
		return
	}
	_ = conn.WriteJSON(map[string]any{"op": "event", "turnSeq": 1, "opId": start.OpID, "data": map[string]any{"type": "prompt_begin"}})
	w.started <- start.OpID
	stopped := make(chan struct{})
	final := make(chan link.TurnDelivery, 1)
	go w.readControls(conn, start.OpID, stopped, final)
	reason := "end_turn"
	select {
	case <-stopped:
		_ = conn.WriteJSON(map[string]any{"op": "cancel_ack", "opId": start.OpID, "status": "cancelling"})
		reason = "cancelled"
	case <-w.release:
	case ack, ok := <-final:
		if ok {
			w.t.Errorf("ACK before prompt_done: %+v", ack)
		}
		return
	}
	_ = conn.WriteJSON(map[string]any{"op": "event", "turnSeq": 2, "opId": start.OpID, "data": map[string]any{"type": "prompt_done", "stopReason": reason}})
	// Only this goroutine writes to the socket, including the release after
	// the server has committed the terminal frame.
	ack, ok := <-final
	if !ok || !sandboxtest.ValidDelivery(ack, r) || ack.OpID != start.OpID || ack.Position != 2 {
		w.t.Errorf("missing or mismatched final ACK for %s: %+v", start.OpID, ack)
		return
	}
	ack.Op = link.TurnReleased
	w.mu.Lock()
	defer w.mu.Unlock()
	if err := conn.WriteJSON(ack); err != nil {
		w.t.Error(err)
		return
	}
	w.released = append(w.released, ack.ReplyID)
}

func (w *reviewedWorker) readControls(conn *websocket.Conn, op string, stopped chan struct{}, final chan<- link.TurnDelivery) {
	defer close(final)
	stop := sync.OnceFunc(func() { close(stopped) })
	for {
		var control link.TurnDelivery
		if conn.ReadJSON(&control) != nil {
			return
		}
		switch control.Op {
		case "cancel":
			w.cancels.Add(1)
			if control.OpID == op {
				stop()
			} else {
				w.t.Errorf("cancel for %s on %s", control.OpID, op)
			}
		case link.TurnAck:
			final <- control
			return
		}
	}
}

func (w *reviewedWorker) assertReleases(t *testing.T, b, c string) {
	t.Helper()
	w.mu.Lock()
	defer w.mu.Unlock()
	want := []string{"reply:" + b, "reply:" + c}
	if !slices.Equal(w.released, want) {
		t.Fatalf("released replies %v, want %v", w.released, want)
	}
	t.Logf("released B and C once each, total=%d", len(w.released))
}

func TestPostgresCancelAfterReview(t *testing.T) {
	for _, stopB := range []bool{false, true} {
		name := "finish-B"
		if stopB {
			name = "stop-B"
		}
		t.Run(name, func(t *testing.T) { checkStopAfterReview(t, stopB) })
	}
}

func checkStopAfterReview(t *testing.T, stopB bool) {
	t.Helper()
	f := newActionFixture(t, messageapi.ToolCallStatusUnset, false)
	w := &reviewedWorker{t: t, started: make(chan string, 4), release: make(chan struct{})}
	release := sync.OnceFunc(func() { close(w.release) })
	defer release()
	mux := http.NewServeMux()
	mux.Handle("/", f.origin.Config.Handler)
	mux.HandleFunc(link.TurnStartPath, w.serve)
	f.origin = httptest.NewServer(mux)
	t.Cleanup(f.origin.Close)
	r := runActionFixture(t, f)
	r.checkWakeups(t)
	r.refresh(t, r.peer)
	late := conversationopsapi.CancelInput{TurnID: r.a, ControlID: uuid.NewString()}
	result, err := r.owner.Cancel(t.Context(), r.key, "alice", late)
	want := conversationopsapi.CancelResult{CancelInput: late, OK: true, State: conversationapi.TurnFailed}
	if err != nil || result != want {
		t.Fatal(result, err)
	}
	r.refresh(t, r.peer)
	if ok, err := r.peer.DecideActionReview(t.Context(), r.key, "alice", r.a, conversationturn.ReviewContinue); !ok || err != nil {
		t.Fatal(ok, err)
	}
	waitFor(t, "B dispatched", func() bool { return len(w.started) > 0 })
	if op := <-w.started; op != gateway.TurnOperation(r.b) {
		t.Fatal("unexpected first operation", op)
	}
	if id := actionEnqueue(t, r.peer, r.key, "A"); id != r.a {
		t.Fatal("lost original turn receipt", id)
	}
	for _, input := range []conversationopsapi.CancelInput{late, {TurnID: r.a, ControlID: uuid.NewString()}} {
		for _, s := range []*Service{r.owner, r.peer} {
			ack, err := s.Cancel(t.Context(), r.key, "alice", input)
			if err != nil || !ack.OK || ack.CancelInput != input || ack.State != result.State {
				t.Fatal(ack, err)
			}
		}
	}
	if ok, err := r.owner.DecideActionReview(t.Context(), r.key, "alice", r.a, conversationturn.ReviewCancel); ok || err != nil {
		t.Fatal("late discard", ok, err)
	}
	rows, err := r.owner.runtime.PendingStore().ReadQueue(t.Context(), r.key, false)
	if err != nil || len(rows) != 2 || rows[0].ID != r.b || !rows[0].Started || rows[1].ID != r.c || rows[1].Started || w.cancels.Load() != 0 {
		t.Fatalf("late stop changed B/C: %v cancels=%d err=%v", rows, w.cancels.Load(), err)
	}
	r.assertOperations(t, r.a, r.b)
	wantB, wantStops := conversationapi.TurnSucceeded, int32(0)
	if stopB {
		wantB, wantStops = conversationapi.TurnStopped, 1
		if err := cancelFixtureTurn(t, r.owner, r.key, "alice", r.b); err != nil {
			t.Fatal(err)
		}
		waitFor(t, "C after stopping B", func() bool { return len(w.started) > 0 })
	}
	release()
	waitFor(t, "C finished", func() bool {
		pending, err := r.owner.runtime.PendingStore().HasPending(r.key)
		return err == nil && !pending
	})
	r.assertOperations(t, r.a, r.b, r.c)
	w.assertReleases(t, r.b, r.c)
	states, err := r.peer.TurnStates(t.Context(), r.key, "alice", []string{r.a, r.b, r.c})
	if err != nil || states[r.a] != conversationapi.TurnFailed || states[r.b] != wantB || states[r.c] != conversationapi.TurnSucceeded || w.cancels.Load() != wantStops {
		t.Fatalf("states=%v native cancels=%d err=%v", states, w.cancels.Load(), err)
	}
	t.Logf("starts=A,B,C POST=%d lookup=%d native cancels=%d", f.posts.Load(), f.gets.Load(), w.cancels.Load())
}
