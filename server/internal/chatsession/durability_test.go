package chatsession

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"reflect"
	"sync/atomic"
	"testing"

	"gorm.io/gorm"

	"github.com/cocofhu/grasp/internal/databasetest"
)

func TestFailedEditsKeepLastCommittedQueue(t *testing.T) {
	h := newHarness()
	gate := h.hold("a")
	cfg := h.config()
	cfg.Capacity = 4
	var fail atomic.Bool
	var p persisted
	cfg.Persist = func(active *testItem, running bool, pending []*testItem) error {
		if fail.Load() {
			return errors.New("store unavailable")
		}
		return p.record(active, running, pending)
	}
	s := New(cfg)
	fail.Store(true)
	if _, err := s.Enqueue(&testItem{id: "rejected"}, nil); !errors.Is(err, ErrPendingSave) || !s.Idle() || len(h.events()) != 0 {
		t.Fatalf("first insert: err=%v frames=%v", err, h.events())
	}
	fail.Store(false)
	for _, id := range []string{"a", "b", "c"} {
		if _, err := s.Enqueue(&testItem{id: id}, nil); err != nil {
			t.Fatal(err)
		}
	}
	waitFor(t, func() bool { return h.last(EventTurnBegin) != nil })
	before, events := s.Snapshot(), h.events()
	fail.Store(true)
	check := func(err error) {
		t.Helper()
		if !errors.Is(err, ErrPendingSave) || !reflect.DeepEqual(s.Snapshot(), before) || !reflect.DeepEqual(h.events(), events) || s.CancelRequested() {
			t.Fatalf("failed edit visible: err=%v snapshot=%+v events=%v", err, s.Snapshot(), h.events())
		}
	}
	_, err := s.Enqueue(&testItem{id: "rejected"}, nil)
	check(err)
	check(s.Remove("b"))
	check(s.Reorder([]string{"c", "b"}))
	check(s.CancelChecked(true))
	ok, err := s.CancelActiveChecked("a", true)
	if ok {
		t.Fatal("cancel reported success without a durable clear")
	}
	check(err)
	fail.Store(false)
	if err := s.Remove("c"); err != nil || p.last() != "a*|b" {
		t.Fatalf("retry skipped failed revision: err=%v saved=%s", err, p.last())
	}
	close(gate)
	h.waitIdle(t)
	if !reflect.DeepEqual(h.ran, []string{"a", "b"}) {
		t.Fatalf("unexpected executions: %v", h.ran)
	}
}

func TestPumpRequiresDurableStartAndRetriesFinish(t *testing.T) {
	h := newHarness()
	cfg := h.config()
	var starts, ends atomic.Int32
	cfg.Persist = func(_ *testItem, running bool, tail []*testItem) error {
		if running && starts.Add(1) == 1 || !running && len(tail) == 0 && ends.Add(1) == 1 {
			return errors.New("transient outage")
		}
		return nil
	}
	execute := cfg.Execute
	cfg.Execute = func(ctx context.Context, item *testItem) (bool, error) {
		if starts.Load() != 2 {
			t.Error("Agent called before the start was committed")
		}
		return execute(ctx, item)
	}
	s := New(cfg)
	if _, err := s.Enqueue(&testItem{id: "a"}, nil); err != nil {
		t.Fatal(err)
	}
	h.waitIdle(t)
	if ends.Load() != 2 || !reflect.DeepEqual(h.ran, []string{"a"}) {
		t.Fatalf("finish writes=%d executions=%v", ends.Load(), h.ran)
	}
}

func TestPersisterRejectsIncompleteSnapshots(t *testing.T) {
	db, err := databasetest.OpenSQLiteTest(filepath.Join(t.TempDir(), "pending.db"))
	if err != nil {
		t.Fatal(err)
	}
	type payload struct {
		ID   string
		Body any
	}
	store := NewPendingStore(db)
	save := Persister(store, "solo", "a", func(q payload) string { return q.ID })
	valid := payload{ID: "valid"}
	invalid := payload{ID: "invalid", Body: make(chan int)}
	if err := save(payload{}, false, []payload{valid}); err != nil {
		t.Fatal(err)
	}
	if err := save(invalid, true, nil); err == nil {
		t.Error("encoded invalid active item")
	}
	if err := save(valid, true, []payload{invalid}); err == nil {
		t.Error("encoded invalid pending item")
	}
	saved, _, err := store.Load("solo")
	if err != nil || len(saved["a"]) != 1 || saved["a"][0].Started || saved["a"][0].ID != valid.ID {
		t.Fatalf("partial queue committed: %+v err=%v", saved, err)
	}
}

// lostAckPool makes Commit return the same error after both possible outcomes.
type lostAckPool struct {
	*sql.DB
	rollback bool
}

func (p *lostAckPool) BeginTx(ctx context.Context, opts *sql.TxOptions) (gorm.ConnPool, error) {
	tx, err := p.DB.BeginTx(ctx, opts)
	if err != nil {
		return nil, err
	}
	return &lostAckTx{tx, p.rollback}, nil
}

type lostAckTx struct {
	*sql.Tx
	rollback bool
}

func (tx *lostAckTx) Commit() error {
	if tx.rollback {
		if err := tx.Rollback(); err != nil {
			return err
		}
	} else if err := tx.Tx.Commit(); err != nil {
		return err
	}
	return errors.New("lost commit acknowledgement")
}

func TestPendingStoreVerifiesUncertainCommit(t *testing.T) {
	db, err := databasetest.OpenSQLiteTest(filepath.Join(t.TempDir(), "pending.db"))
	if err != nil {
		t.Fatal(err)
	}
	conn, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	db = db.Session(&gorm.Session{NewDB: true, Context: t.Context()})
	pool := &lostAckPool{DB: conn}
	db.Statement.ConnPool = pool
	store := NewPendingStore(db)
	initial := []PendingTurn{{ID: "a", Payload: []byte("one")}, {ID: "b", Payload: []byte("two")}}
	if err := store.Save("solo", "a", initial); err != nil {
		t.Fatalf("missed committed write: %v", err)
	}
	pool.rollback = true
	for _, attempt := range [][]PendingTurn{
		nil,
		{initial[1], initial[0]},
		{{ID: "a", Started: true, Payload: initial[0].Payload}, initial[1]},
		{{ID: "a", Payload: []byte("changed")}, initial[1]},
	} {
		if err := store.Save("solo", "a", attempt); err == nil {
			t.Fatalf("accepted rolled-back edit: %v", attempt)
		}
	}
	pool.rollback = false
	if err := store.Clear("solo", "a", nil); err != nil {
		t.Fatalf("missed committed removal: %v", err)
	}
}
