package turnqueue

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"testing"
	"time"

	"gorm.io/gorm"

	"github.com/cocofhu/grasp/internal/databasetest"
	turnqueueschema "github.com/cocofhu/grasp/plugins/conversation/queue/schema"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/message"
)

func executionHead(claim string) []PendingTurn {
	return []PendingTurn{{ID: "turn", Started: true, Payload: fmt.Appendf(nil, `{"ID":"turn","Claim":%q}`, claim)}}
}

func TestIndependentSessionExecutions(t *testing.T) {
	testServerStores(t, func(t *testing.T, db *gorm.DB) {
		nodes := []*PendingStore{NewPendingStore(db), NewPendingStore(db)}
		const count = 12
		for n := range count {
			id := fmt.Sprintf("chat-%d", n)
			payload := fmt.Appendf(nil, `{"ID":%q,"Claim":%q}`, "turn-"+id, "owner-"+id)
			head := []PendingTurn{{ID: "turn-" + id, Started: true, Payload: payload}}
			if err := nodes[n%2].Fenced().Save(id, head); err != nil {
				t.Fatal(err)
			}
		}
		for n := range count {
			id := fmt.Sprintf("chat-%d", n)
			if epoch, err := nodes[(n+1)%2].ActiveEpoch(t.Context(), id, "turn-"+id, "owner-"+id); err != nil || epoch != 1 {
				t.Fatalf("session %s: epoch %d, error %v", id, epoch, err)
			}
		}
	})
}

func TestExecutionFencing(t *testing.T) {
	testServerStores(t, verifyExecutionFence)
}
func verifyExecutionFence(t *testing.T, db *gorm.DB) {
	t.Helper()
	const key = "session"
	a, b := NewPendingStore(db).Fenced(), NewPendingStore(db).Fenced()
	initial, replacement := executionHead("alpha"), executionHead("bravo")
	if err := a.Save(key, initial); err != nil {
		t.Fatal(err)
	}
	epoch := func(claim string, want int64) {
		t.Helper()
		got, err := a.ActiveEpoch(t.Context(), key, "turn", claim)
		if got != want || want == 0 && !errors.Is(err, ErrQueueReplaced) || want > 0 && err != nil {
			t.Fatalf("epoch %q: got %d %v want %d", claim, got, err, want)
		}
	}
	epoch("alpha", 1)
	if _, err := a.ActiveEpoch(t.Context(), key, "other", "alpha"); !errors.Is(err, ErrQueueReplaced) {
		t.Fatalf("other turn: %v", err)
	}
	b.Expect(initial)
	if err := b.Save(key, replacement); !errors.Is(err, ErrQueueReplaced) {
		t.Fatalf("live takeover: %v", err)
	}
	if err := execution(db, key).UpdateColumn("expires_at", gorm.Expr("expires_at - 1000")).Error; err != nil {
		t.Fatal(err)
	}
	if err := a.renew(t.Context(), key, "alpha", 1); err != nil {
		t.Fatal(err)
	}
	if err := execution(db, key).UpdateColumn("expires_at", 0).Error; err != nil {
		t.Fatal(err)
	}
	if err := a.renew(t.Context(), key, "alpha", 1); !errors.Is(err, ErrQueueReplaced) {
		t.Fatalf("revived: %v", err)
	}
	epoch("alpha", 0)
	if err := a.Save(key, initial); !errors.Is(err, ErrQueueReplaced) {
		t.Fatalf("expired checkpoint: %v", err)
	}
	if err := a.Save(key, nil); !errors.Is(err, ErrQueueReplaced) {
		t.Fatalf("expired completion: %v", err)
	}
	if ok, err := OwnsTurn(db, key, "turn", "alpha"); err != nil || ok {
		t.Fatalf("expired transcript: %v %v", ok, err)
	}
	if err := db.Transaction(func(tx *gorm.DB) error { return GuardInterrupted(tx, key, "turn", "alpha") }); err != nil {
		t.Fatal(err)
	}
	if err := b.Save(key, replacement); err != nil {
		t.Fatal(err)
	}
	epoch("alpha", 0)
	epoch("bravo", 2)
	if err := a.Relinquish(t.Context(), key, "alpha"); err != nil {
		t.Fatal(err)
	}
	if err := a.Save(key, nil); !errors.Is(err, ErrQueueReplaced) {
		t.Fatalf("late completion: %v", err)
	}
	if err := GuardInterrupted(db, key, "turn", "alpha"); !errors.Is(err, ErrQueueReplaced) {
		t.Fatalf("late settlement: %v", err)
	}
	if err := GuardInterrupted(db, key, "turn", "bravo"); !errors.Is(err, ErrQueueReplaced) {
		t.Fatalf("live settlement: %v", err)
	}
	if ok, err := OwnsTurn(db, key, "turn", "bravo"); err != nil || !ok {
		t.Fatalf("successor: %v %v", ok, err)
	}
	if err := b.Save(key, nil); err != nil {
		t.Fatal(err)
	}
	if err := a.Save(key, initial); !errors.Is(err, ErrQueueReplaced) {
		t.Fatalf("replay: %v", err)
	}
	c := NewPendingStore(db).Fenced()
	if err := c.Save(key, executionHead("charlie")); err != nil {
		t.Fatal(err)
	}
	if c.currentEpoch(key, "charlie") != 3 {
		t.Fatal("epoch reused after idle")
	}
}

func TestTakeoverRollsBackWithQueue(t *testing.T) {
	testServerStores(t, func(t *testing.T, db *gorm.DB) {
		const key = "session"
		a, b := NewPendingStore(db).Fenced(), NewPendingStore(db).Fenced()
		original := executionHead("alpha")
		if err := a.Save(key, original); err != nil {
			t.Fatal(err)
		}
		if err := a.Relinquish(t.Context(), key, "alpha"); err != nil {
			t.Fatal(err)
		}
		b.Expect(original)
		rejected := errors.New("write rejected")
		b.onDiscard = func(context.Context, string, []string) error { return rejected }
		if err := b.Clear(key, func(bool, []byte) (bool, error) { return true, nil }); !errors.Is(err, rejected) {
			t.Fatalf("rollback: %v", err)
		}
		var lease turnqueueschema.ChatExecution
		if err := execution(db, key).Take(&lease).Error; err != nil || lease.Claim == nil || *lease.Claim != "alpha" || lease.Epoch != 1 || !a.matches(key, original) {
			t.Fatalf("partial commit: %v %v", lease, err)
		}
	})
}

func TestHeartbeatRetriesTransientWrite(t *testing.T) {
	db := databasetest.Temporary(t)
	p := NewPendingStore(db).Fenced()
	if err := p.Save("chat", executionHead("alpha")); err != nil {
		t.Fatal(err)
	}
	// A stale epoch fails the locking read and never reaches UPDATE.
	reads, attempts := 0, 0
	if err := db.Callback().Query().Before("gorm:query").Register("observe_lease", func(tx *gorm.DB) {
		if tx.Statement.Table == "chat_executions" {
			reads++
		}
	}); err != nil {
		t.Fatal(err)
	}
	if err := db.Callback().Update().Before("gorm:update").Register("interrupt_renewal", func(tx *gorm.DB) {
		attempts++
		if attempts == 1 {
			_ = tx.AddError(errors.New("temporary disconnect"))
		}
	}); err != nil {
		t.Fatal(err)
	}
	if err := p.heartbeat(t.Context(), "chat", "alpha", 1); err != nil || attempts != 2 {
		t.Fatalf("attempts=%d err=%v", attempts, err)
	}
	if err := p.heartbeat(t.Context(), "chat", "alpha", 2); !errors.Is(err, ErrQueueReplaced) || reads != 3 || attempts != 2 {
		t.Fatalf("lost lease: reads=%d writes=%d err=%v", reads, attempts, err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if err := p.heartbeat(ctx, "chat", "alpha", 1); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}

func TestLostLeasePreservesDispatchedQueue(t *testing.T) {
	db := databasetest.Temporary(t)
	p := NewPendingStore(db).Fenced()
	h := newHarness()
	cfg := h.config()
	active := make(chan struct{})
	observed := make(chan error, 1)
	cfg.Execute = func(ctx context.Context, _ *testItem) (bool, error) {
		close(active)
		<-ctx.Done()
		observed <- context.Cause(ctx)
		return false, ctx.Err()
	}
	cfg.Persist = func(item *testItem, busy bool, pending []*testItem) error {
		if busy {
			return p.Save("chat", executionHead(item.id))
		}
		if len(pending) == 0 {
			return p.Save("chat", nil)
		}
		return nil
	}
	var q *Session[*testItem]
	owner := func(it *testItem) string { return it.id }
	cfg.HoldActive = func(it *testItem) (func(bool), error) { return q.WatchExecution(p, "chat", it.id, owner), nil }
	q = New(cfg)
	if _, err := q.Enqueue(&testItem{id: "alpha"}, nil); err != nil {
		t.Fatal(err)
	}
	select {
	case <-active:
	case <-time.After(3 * time.Second):
		t.Fatal("not dispatched")
	}
	q.detachOwner(t.Context(), "earlier", owner)
	if err := p.Relinquish(t.Context(), "chat", "alpha"); err != nil {
		t.Fatal(err)
	}
	select {
	case cause := <-observed:
		if !errors.Is(cause, message.ErrExecutionLost) {
			t.Fatal(cause)
		}
	case <-time.After(2 * heartbeatInterval):
		t.Fatal("expired observer did not exit")
	}
	h.waitIdle(t)
	if !p.matches("chat", executionHead("alpha")) || h.last(EventTurnDone) != nil || h.last(EventError) != nil {
		t.Fatal("detaching an observer settled the durable operation")
	}
}

func TestUnreachableObserverYieldsWithoutAdvancing(t *testing.T) {
	h := newHarness()
	wait := h.hold("a")
	h.errs["a"] = message.ErrExecutionLost
	cfg := h.config()
	var saved []string
	cfg.Persist = func(active *testItem, busy bool, pending []*testItem) error {
		saved = nil
		if busy {
			saved = append(saved, active.id)
		}
		for _, item := range pending {
			saved = append(saved, item.id)
		}
		return nil
	}
	var released []bool
	cfg.HoldActive = func(*testItem) (func(bool), error) {
		return func(retire bool) { released = append(released, retire) }, nil
	}
	q := New(cfg)
	for _, id := range []string{"a", "b"} {
		if _, err := q.Enqueue(&testItem{id: id}, nil); err != nil {
			t.Fatal(err)
		}
	}
	close(wait)
	h.waitIdle(t)
	if !slices.Equal(saved, []string{"a", "b"}) || !slices.Equal(h.ran, []string{"a"}) ||
		!slices.Equal(released, []bool{false}) || h.last(EventTurnDone) != nil || h.last(EventError) != nil {
		t.Fatal("observer changed the durable FIFO", saved, h.ran, released, h.events())
	}
}
