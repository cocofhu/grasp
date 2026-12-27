package session

import (
	"net"
	"net/http"
	"net/http/httptest"
	"slices"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/gorilla/websocket"

	"github.com/cocofhu/grasp/link"
	turnqueue "github.com/cocofhu/grasp/plugins/conversation/queue"
	messageapi "github.com/cocofhu/grasp/plugins/conversation/records/api/message"
	conversationturn "github.com/cocofhu/grasp/plugins/conversation/records/api/turn"
)

func TestObservationWindowStartsOnDisconnect(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var since time.Time
		time.Sleep(2 * turnqueue.ObservationWindow)
		if observationExpired(&since) {
			t.Fatal("a long running turn lost its recovery window")
		}
		time.Sleep(turnqueue.ObservationWindow - time.Millisecond)
		if observationExpired(&since) {
			t.Fatal("premature lease release")
		}
		time.Sleep(time.Millisecond)
		if !observationExpired(&since) {
			t.Fatal("retry reset the recovery window")
		}
	})
}

// Use the real resident, including the credentials and launch selected on
// each attach. Only the supervisor, Worker and external service are doubles.
type lossFixture struct {
	*actionFixture
	final          *deliveryWorker
	secret         atomic.Value
	boot, current  string
	ready, release chan struct{}
	once           sync.Once
}

func (f *lossFixture) serve(w http.ResponseWriter, r *http.Request) {
	switch r.URL.Path {
	case link.TurnObservePath:
		f.observe(w, r)
		return
	case link.TurnStartPath:
		f.mu.Lock()
		f.starts = append(f.starts, r.URL.Query().Get("operation"))
		first := len(f.starts) == 1
		f.mu.Unlock()
		if first && f.final != nil {
			f.final.serve(w, r)
			return
		}
		if first {
			conn, err := (&websocket.Upgrader{}).Upgrade(w, r, nil)
			if err != nil {
				f.t.Error(err)
				return
			}
			defer func() { _ = conn.Close() }()
			f.deliver(conn, r, r.URL.Query().Get("operation"))
			return
		}
	}
	if r.Method == http.MethodPut {
		w.Header().Set("X-Grasp-Generation", "boot.original")
		w.WriteHeader(http.StatusNoContent)
		return
	}
	f.origin.Config.Handler.ServeHTTP(w, r)
}

func (f *lossFixture) observe(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	gen := r.Header.Get("X-Grasp-Generation")
	if gen != "boot.original" || q.Get("operation") != f.operations()[0] || q.Get("epoch") != "2" ||
		r.Header.Get("X-Grasp-Platform-Authorization") != "" {
		f.t.Error("observation escaped original operation")
	}
	if f.final != nil && (q.Get("after") != "2" || q.Get("final") != "1" || q.Has("receiptCallId")) {
		f.t.Error("replayed a committed reply")
	}
	if q.Has("receiptCallId") {
		if q.Get("receiptCallId") != fixtureCall {
			f.t.Error("wrong action")
		}
		f.gets.Add(1)
	} else {
		// No HTTP status by itself, or even a proof for another cursor,
		// can terminate a recoverable operation.
		switch f.observes.Add(1) {
		case 1:
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		case 2:
			w.WriteHeader(http.StatusNotFound)
			return
		case 3:
			w.WriteHeader(http.StatusConflict)
			return
		case 4:
			w.Header().Set(link.TurnLossHeader, link.TurnLossProof(f.secret.Load().([]byte), r.URL.RequestURI()+"0", gen, f.boot, f.current))
			w.WriteHeader(http.StatusGone)
			return
		}
		f.once.Do(func() { close(f.ready) })
		select {
		case <-f.release:
		case <-f.t.Context().Done():
			return
		}
	}
	w.Header().Set(link.TurnLossHeader, link.TurnLossProof(f.secret.Load().([]byte), r.URL.RequestURI(), gen, f.boot, f.current))
	w.WriteHeader(http.StatusGone)
}

func TestWorkerLossPostgres(t *testing.T) {
	for _, mode := range []string{"missing", "replaced", "runner", "unknown-action"} {
		t.Run(mode, func(t *testing.T) { checkLoss(t, mode) })
	}
}

func checkLoss(t *testing.T, mode string) {
	t.Helper()
	f := &lossFixture{actionFixture: newActionFixture(t, messageapi.ToolCallStatusUnset, false),
		boot: "boot", ready: make(chan struct{}), release: make(chan struct{})}
	if mode == "runner" {
		f.boot = "next"
	}
	if mode == "replaced" {
		f.current = "boot.next"
	}
	if mode != "unknown-action" {
		f.final = &deliveryWorker{t: t, acks: make(chan link.TurnDelivery, 1), discard: f.disconnect, takeover: true}
	}
	release := sync.OnceFunc(func() { close(f.release) })
	disconnect := sync.OnceFunc(func() { close(f.disconnect) })
	defer release()
	defer disconnect()
	srv := httptest.NewServer(http.HandlerFunc(f.serve))
	t.Cleanup(srv.Close)
	owner, peer := deliveryReplicas(t, srv.Listener.Addr().(*net.TCPAddr).Port, nil)
	row := streamChatRow(t, owner, testProject(t, owner, nil))
	sb, err := owner.sbx.AttachResident(t.Context(), row.SandboxID)
	if err != nil {
		t.Fatal(err)
	}
	f.secret.Store([]byte(sb.Password))
	r := &actionRun{fixture: f.actionFixture, owner: owner, peer: peer, key: row.ID}
	if f.final != nil {
		r.a = actionEnqueue(t, owner, row.ID, "A")
		ack := f.final.next(t)
		if ack.ReplyID != "reply:"+r.a || ack.Position != 2 || ack.Epoch != 1 {
			t.Fatal("wrong first ACK")
		}
		assertFinalStored(t, peer, row.ID, r.a, 2)
	} else {
		r.awaitDelivery(t)
	}
	r.b = actionEnqueue(t, owner, row.ID, "B")
	if f.final == nil {
		r.c = actionEnqueue(t, owner, row.ID, "C")
	}
	leaveAbandonedHead(t, owner, row.ID)
	peer.RestoreQueuedTurns()
	disconnect()
	waitFor(t, "verified observation", func() bool {
		select {
		case <-f.ready:
			return true
		default:
			return false
		}
	})
	if f.final == nil {
		r.assertPending(t, true)
	} else {
		if n, active := pendingTurnCount(t, peer, row.ID); n != 2 || active != 1 || len(f.operations()) != 1 {
			t.Fatal("unproven failure advanced queue", n, active)
		}
		assertFinalStored(t, peer, row.ID, r.a, 2)
	}
	release()
	waitFor(t, "old lease retired", owner.findQueue(row.ID).Idle)
	waitFor(t, "observation settled", peer.findQueue(row.ID).Idle)
	if f.final == nil {
		r.refresh(t, owner)
		r.refresh(t, peer)
		if ok, err := peer.DecideActionReview(t.Context(), row.ID, "alice", r.a, conversationturn.ReviewCancel); err != nil || !ok {
			t.Fatal("review decision", ok, err)
		}
		r.assertOperations(t, r.a)
		if n, _ := pendingTurnCount(t, peer, row.ID); n != 0 {
			t.Fatal("still queued after decision")
		}
		t.Log("send=1 lookup=1 B,C frozen across replicas until cancel")
		return
	}
	history, err := peer.Messages(row.ID, "alice")
	if err != nil || len(history) != 4 || history[1].ID != "reply:"+r.a || history[1].Content != "answer" ||
		history[1].Status != messageapi.ConversationMessageStatusOK || history[1].Usage == nil || history[1].Usage.Total() != 22 ||
		history[3].ID != "reply:"+r.b || history[3].Status != messageapi.ConversationMessageStatusOK ||
		!slices.Equal(f.operations(), []string{link.TurnOperation(r.a), link.TurnOperation(r.b)}) {
		t.Fatal("wrong history or repeated dispatch", len(history), f.operations(), err)
	}
	// Only B omits usage. The sole ledger event must still be A's 17+5.
	assertDeliveryLedger(t, peer, row.ID, 1)
	t.Logf("A saved once before loss, tokens=22, B completed, starts=2 observations=%d", f.observes.Load())
}
