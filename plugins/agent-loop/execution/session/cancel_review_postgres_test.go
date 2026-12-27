package session

import (
	"net/http"
	"net/http/httptest"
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
	started chan string
	release chan struct{}
	cancels atomic.Int32
}

func (w *reviewedWorker) serve(rw http.ResponseWriter, r *http.Request) {
	up := websocket.Upgrader{}
	conn, err := up.Upgrade(rw, r, nil)
	if err != nil {
		return
	}
	defer func() { _ = conn.Close() }()
	var start struct{ Op, OpID string }
	if conn.ReadJSON(&start) != nil || start.Op != link.TurnStart || conn.WriteJSON(sandboxtest.TurnSnapshot(r, nil)) != nil {
		return
	}
	_ = conn.WriteJSON(map[string]any{"op": "event", "turnSeq": 1, "opId": start.OpID, "data": map[string]any{"type": "prompt_begin"}})
	w.started <- start.OpID
	stopped, disconnected := make(chan struct{}), make(chan struct{})
	stop := sync.OnceFunc(func() { close(stopped) })
	go func() {
		defer close(disconnected)
		for {
			var control struct{ Op, OpID string }
			if conn.ReadJSON(&control) != nil {
				return
			}
			if control.Op == "cancel" {
				w.cancels.Add(1)
				if control.OpID == start.OpID {
					stop()
				}
			}
		}
	}()
	reason := "end_turn"
	select {
	case <-stopped:
		_ = conn.WriteJSON(map[string]any{"op": "cancel_ack", "opId": start.OpID, "status": "cancelling"})
		reason = "cancelled"
	case <-w.release:
	case <-disconnected:
		return
	}
	_ = conn.WriteJSON(map[string]any{"op": "event", "turnSeq": 2, "opId": start.OpID, "data": map[string]any{"type": "prompt_done", "stopReason": reason}})
	// Keep the stream alive until the observer consumes the terminal frame.
	<-disconnected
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
	w := &reviewedWorker{started: make(chan string, 4), release: make(chan struct{})}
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
	states, err := r.peer.TurnStates(t.Context(), r.key, "alice", []string{r.a, r.b, r.c})
	if err != nil || states[r.a] != conversationapi.TurnFailed || states[r.b] != wantB || states[r.c] != conversationapi.TurnSucceeded || w.cancels.Load() != wantStops {
		t.Fatalf("states=%v native cancels=%d err=%v", states, w.cancels.Load(), err)
	}
	t.Logf("starts=A,B,C POST=%d lookup=%d native cancels=%d", f.posts.Load(), f.gets.Load(), w.cancels.Load())
}
