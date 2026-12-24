package turnqueue

import (
	"context"
	"errors"
	"maps"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/cocofhu/grasp/internal/databasetest"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/message"
)

type persisted struct {
	mu     sync.Mutex
	states []string
}

func (p *persisted) record(active *testItem, hasActive bool, pending []*testItem) error {
	ids := make([]string, 0, len(pending))
	for _, it := range pending {
		ids = append(ids, it.id)
	}
	head := ""
	if hasActive {
		head = active.id + "*"
	}
	p.mu.Lock()
	p.states = append(p.states, head+"|"+strings.Join(ids, ","))
	p.mu.Unlock()
	return nil
}

func (p *persisted) last() string {
	p.mu.Lock()
	defer p.mu.Unlock()
	if len(p.states) == 0 {
		return ""
	}
	return p.states[len(p.states)-1]
}

func TestSessionPersistTracksUnfinishedTurns(t *testing.T) {
	h := newHarness()
	var p persisted
	cfg := h.config()
	cfg.Capacity = 4
	cfg.Persist = p.record
	s := New(cfg)

	releaseA := h.hold("a")
	if _, err := s.Enqueue(&testItem{id: "a"}, nil); err != nil {
		t.Fatal(err)
	}
	if got := p.last(); got != "|a" && got != "a*|" {
		t.Fatalf("Enqueue returned before storing the turn: %q", got)
	}
	waitFor(t, func() bool { return p.last() == "a*|" })
	for _, id := range []string{"b", "c", "d"} {
		h.hold(id)
		if _, err := s.Enqueue(&testItem{id: id}, nil); err != nil {
			t.Fatal(err)
		}
	}
	if got := p.last(); got != "a*|b,c,d" {
		t.Fatalf("after enqueue = %q", got)
	}
	if err := s.Remove("c"); err != nil {
		t.Fatal(err)
	}
	if got := p.last(); got != "a*|b,d" {
		t.Fatalf("after remove = %q", got)
	}
	if err := s.Reorder([]string{"d", "b"}); err != nil {
		t.Fatal(err)
	}
	if got := p.last(); got != "a*|d,b" {
		t.Fatalf("after reorder = %q", got)
	}
	close(releaseA)
	waitFor(t, func() bool { return p.last() == "d*|b" })
	s.Cancel(true)
	if got := p.last(); got != "d*|" {
		t.Fatalf("after clearing cancel = %q", got)
	}
	h.waitIdle(t)
	if got := p.last(); got != "|" {
		t.Fatalf("finished session still stores %q", got)
	}
}

func TestActiveCheckpointSurvivesQueueEdits(t *testing.T) {
	h := newHarness()
	h.hold("first")
	cfg := h.config()
	var saved atomic.Pointer[testItem]
	rejected := &testItem{id: "first"}
	cfg.Persist = func(active *testItem, _ bool, _ []*testItem) error {
		if active == rejected {
			return ErrPendingSave
		}
		saved.Store(active)
		return nil
	}
	s := New(cfg)
	defer s.Cancel(true)
	original := &testItem{id: "first"}
	if _, err := s.Enqueue(original, nil); err != nil {
		t.Fatal(err)
	}
	waitFor(t, func() bool { return s.View().HasActive })
	if err := s.CheckpointActive(&testItem{id: "stale"}); err != ErrNotFound {
		t.Fatalf("stale checkpoint returned %v", err)
	}
	if err := s.CheckpointActive(rejected); err != ErrPendingSave || s.View().Active != original || saved.Load() != original {
		t.Fatalf("failed checkpoint changed active item: %v", err)
	}
	marked := &testItem{id: "first"}
	if err := s.CheckpointActive(marked); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Enqueue(&testItem{id: "second"}, nil); err != nil || saved.Load() != marked {
		t.Fatalf("queue edit lost the active checkpoint: %v", err)
	}
}

func TestSessionRestoreRunsStoredTurnsInOrder(t *testing.T) {
	h := newHarness()
	var p persisted
	cfg := h.config()
	cfg.Capacity = 1
	cfg.Persist = p.record
	s := New(cfg)
	s.Restore(nil)
	if len(p.states) != 0 {
		t.Fatal("an empty restore must not store anything")
	}
	s.Restore([]*testItem{{id: "x"}, {id: "y"}})
	h.waitIdle(t)
	h.mu.Lock()
	ran := strings.Join(h.ran, ",")
	h.mu.Unlock()
	if ran != "x,y" {
		t.Fatalf("restored turns ran %q, want x,y past the capacity of 1", ran)
	}
	if got := p.last(); got != "|" {
		t.Fatalf("finished restore still stores %q", got)
	}
}

func TestSessionPersistNeverRegresses(t *testing.T) {
	var p persisted
	s := New(Config[*testItem]{View: func(it *testItem) ItemView { return ItemView{ID: it.id} }, Persist: p.record})
	newer := persistState[*testItem]{revision: 5, pending: []*testItem{{id: "new"}}}
	older := persistState[*testItem]{revision: 4, pending: []*testItem{{id: "old"}}}
	if err := s.persist(newer); err != nil {
		t.Fatal(err)
	}
	if err := s.persist(older); err != nil {
		t.Fatal(err)
	}
	if got := p.last(); got != "|new" || len(p.states) != 1 {
		t.Fatalf("states = %q, an older state must be skipped", p.states)
	}
}

type storedItem struct {
	ID   string
	Text string
}

func TestPendingStoreKeepsOrderAndEnqueueTime(t *testing.T) {
	db, err := databasetest.OpenSQLiteTest(filepath.Join(t.TempDir(), "pending.db"))
	if err != nil {
		t.Fatal(err)
	}
	store := NewPendingStore(db)
	persist := Persister(store, "k1", func(it *storedItem) string { return it.ID })
	if err := persist(&storedItem{ID: "a", Text: "one"}, true, []*storedItem{{ID: "b", Text: "two"}}); err != nil {
		t.Fatal(err)
	}
	if err := store.Save("k0", []PendingTurn{{ID: "z", Payload: []byte(`{}`)}}); err != nil {
		t.Fatal(err)
	}
	if err := store.Save("k2", []PendingTurn{{ID: "o", Payload: []byte(`{}`)}}); err != nil {
		t.Fatal(err)
	}
	sessions, keys, err := store.Load()
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(keys, ",") != "k1,k0,k2" {
		t.Fatalf("keys = %q, want oldest session first", keys)
	}
	first := sessions["k1"]
	if len(first) != 2 || first[0].ID != "a" || !first[0].Started || first[1].ID != "b" || first[1].Started ||
		string(first[1].Payload) != `{"ID":"b","Text":"two"}` {
		t.Fatalf("k1 turns = %+v", first)
	}
	enqueued := first[1].EnqueuedAt
	if owned, err := store.StillOwnsTurn("k1", "a", "other"); err != nil || owned {
		t.Fatalf("a different claim owns the active turn: %v, %v", owned, err)
	}

	time.Sleep(20 * time.Millisecond)
	if err := persist(&storedItem{ID: "b", Text: "two"}, true, []*storedItem{{ID: "c"}}); err != nil {
		t.Fatal(err)
	}
	sessions, _, _ = store.Load()
	again := sessions["k1"]
	if len(again) != 2 || again[0].ID != "b" || !again[0].Started || again[1].ID != "c" {
		t.Fatalf("rewritten k1 turns = %+v", again)
	}
	if !again[0].EnqueuedAt.Equal(enqueued) {
		t.Fatalf("rewrite moved the enqueue time from %v to %v", enqueued, again[0].EnqueuedAt)
	}
	if err := store.Clear("k1", nil); err != nil {
		t.Fatal(err)
	}
	sessions, _, _ = store.Load()
	if len(sessions["k1"]) != 0 || len(sessions["k0"]) != 1 {
		t.Fatalf("clear touched other sessions: %+v", sessions)
	}
	if len(sessions["k2"]) != 1 {
		t.Fatal("clearing one session removed an unrelated queue")
	}
}

func TestPendingStoreDiscardsOnlyRemovedWaiters(t *testing.T) {
	db, err := databasetest.OpenSQLiteTest(filepath.Join(t.TempDir(), "pending.db"))
	if err != nil {
		t.Fatal(err)
	}
	var discarded []string
	store := NewPendingStore(db).WithDiscard(func(_ context.Context, key string, ids []string) error {
		if key != "session" {
			t.Fatalf("wrong session %q", key)
		}
		slices.Sort(ids)
		discarded = append(discarded, ids...)
		return nil
	})
	for _, turns := range [][]PendingTurn{
		{{ID: "running", Started: true}, {ID: "waiting"}, {ID: "removed"}},
		{{ID: "waiting", Started: true}, {ID: "new"}, {ID: "last"}},
		nil,
	} {
		if err := store.Save("session", turns); err != nil {
			t.Fatal(err)
		}
	}
	if got := strings.Join(discarded, ","); got != "removed,last,new" {
		t.Fatalf("unexpected discarded waiters %v", discarded)
	}
}

func TestPendingStoreStartedByID(t *testing.T) {
	db, err := databasetest.OpenSQLiteTest(filepath.Join(t.TempDir(), "pending.db"))
	if err != nil {
		t.Fatal(err)
	}
	store := NewPendingStore(db)
	persist := Persister(store, "one", func(it *storedItem) string { return it.ID })
	if err := persist(&storedItem{ID: "a"}, true, []*storedItem{{ID: "b"}, {ID: "c"}}); err != nil {
		t.Fatal(err)
	}
	if err := store.Save("two", []PendingTurn{{ID: "d", Payload: []byte(`{}`)}}); err != nil {
		t.Fatal(err)
	}
	if waiting, err := store.WaitingSessions(); err != nil || !slices.Equal(waiting, []string{"two"}) {
		t.Fatalf("expected only the queue without an active head, got %v, err = %v", waiting, err)
	}
	ids := []string{"a", "b", "d", "missing"}
	got, err := store.StartedByID(t.Context(), "one", ids)
	if err != nil || !maps.Equal(got, map[string]bool{"a": true, "b": false}) {
		t.Fatalf("started = %v, err = %v", got, err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := store.StartedByID(ctx, "one", ids); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled read returned %v", err)
	}
	if got, err := store.StartedByID(ctx, "one", nil); err != nil || len(got) != 0 {
		t.Fatalf("empty request = %v, err = %v", got, err)
	}
}

func TestPendingStoreReadOnlyQueueViews(t *testing.T) {
	db, err := databasetest.OpenSQLiteTest(filepath.Join(t.TempDir(), "views.db"))
	if err != nil {
		t.Fatal(err)
	}
	store := NewPendingStore(db)
	for key, turns := range map[string][]PendingTurn{
		"one":   {{ID: "a", Started: true, Payload: []byte("a")}, {ID: "c", Payload: []byte("c")}, {ID: "b", Payload: []byte("b")}},
		"two":   {{ID: "d", Payload: []byte("d")}},
		"other": {{ID: "e", Started: true, Payload: []byte("e")}},
	} {
		if err := store.Save(key, turns); err != nil {
			t.Fatal(err)
		}
	}
	for _, tc := range []struct {
		store *PendingStore
		want  []string
	}{
		{store, []string{"one", "other"}},
		{nil, nil},
	} {
		var ids []string
		scope := tc.store.StartedSessionIDs(t.Context())
		if err := db.Raw("SELECT session_id FROM ? AS started ORDER BY session_id", scope).Scan(&ids).Error; err != nil {
			t.Fatal(err)
		}
		if !slices.Equal(ids, tc.want) {
			t.Fatalf("started sessions = %v, want %v", ids, tc.want)
		}
	}
	keys := []string{"one", "two", "empty"}
	depths, err := store.Depths(t.Context(), keys)
	want := map[string]Depth{"one": {Busy: true, Waiting: 2}, "two": {Waiting: 1}}
	if err != nil || !maps.Equal(depths, want) {
		t.Fatalf("queue depths = %v, err = %v", depths, err)
	}
	for _, payload := range []bool{false, true} {
		items, err := store.ReadQueue(t.Context(), "one", payload)
		if err != nil || len(items) != 3 {
			t.Fatalf("queue read = %v, err = %v", items, err)
		}
		for i, id := range []string{"a", "c", "b"} {
			item := items[i]
			if item.ID != id || item.Started != (i == 0) || (payload && string(item.Payload) != id) || (!payload && item.Payload != nil) {
				t.Errorf("position %d, withPayload=%t: %+v", i, payload, item)
			}
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := store.Depths(ctx, keys); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled depths = %v", err)
	}
	if _, err := store.ReadQueue(ctx, "one", true); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled read = %v", err)
	}
	if _, err := store.Depths(ctx, nil); err != nil {
		t.Fatal(err)
	}
}

func TestPendingStoreWithoutDatabaseStoresNothing(t *testing.T) {
	var nilStore *PendingStore
	if waiting, err := nilStore.WaitingSessions(); waiting != nil || err != nil {
		t.Fatal("nil store must have no waiting queues")
	}
	if _, err := nilStore.StartedByID(t.Context(), "k", []string{"x"}); err == nil {
		t.Fatal("an unavailable queue cannot confirm that a turn is absent")
	}
	if Persister(nilStore, "k", func(it *storedItem) string { return it.ID }) != nil {
		t.Fatal("a store without a database must not install a persist hook")
	}
	if err := NewPendingStore(nil).Save("k", []PendingTurn{{ID: "x"}}); err != nil {
		t.Fatal(err)
	}
	if sessions, keys, err := nilStore.Load(); sessions != nil || keys != nil || err != nil {
		t.Fatal("nil store load must be empty")
	}
	if owned, err := nilStore.StillOwnsTurn("k", "x", "claim"); err != nil || owned {
		t.Fatal("nil store must have no active claim")
	}
}

func TestLiveEditDetachesOnlyOnLostFence(t *testing.T) {
	for _, edit := range []string{"remove", "reorder", "checkpoint", "cancel", "before-cancel"} {
		t.Run(edit, func(t *testing.T) {
			h := newHarness()
			cfg := h.config()
			cfg.Capacity = 4
			started := make(chan context.Context, 1)
			cfg.Execute = func(ctx context.Context, item *testItem) (bool, error) {
				started <- ctx
				<-ctx.Done()
				return false, ctx.Err()
			}
			var failure error
			if edit == "before-cancel" {
				cfg.BeforeCancel = func(*testItem, []*testItem) error { return failure }
			} else {
				cfg.Persist = func(*testItem, bool, []*testItem) error { return failure }
			}
			q := New(cfg)
			for _, id := range []string{"a", "b", "c"} {
				if _, err := q.Enqueue(&testItem{id: id}, nil); err != nil {
					t.Fatal(err)
				}
			}
			var ctx context.Context
			select {
			case ctx = <-started:
			case <-time.After(2 * time.Second):
				t.Fatal("worker never started")
			}
			apply := func() error {
				switch edit {
				case "remove":
					return q.Remove("b")
				case "reorder":
					return q.Reorder([]string{"c", "b"})
				case "checkpoint":
					return q.CheckpointActive(&testItem{id: "a"})
				default:
					return q.CancelChecked(true)
				}
			}
			failure = ErrPendingSave
			if err := apply(); !errors.Is(err, failure) || ctx.Err() != nil {
				t.Fatalf("transient error: edit=%v, cause=%v", err, context.Cause(ctx))
			}
			failure = ErrQueueReplaced
			if err := apply(); !errors.Is(err, failure) || !errors.Is(context.Cause(ctx), message.ErrExecutionLost) {
				t.Fatalf("lost fence: edit=%v, cause=%v", err, context.Cause(ctx))
			}
			h.waitIdle(t)
		})
	}
}

// The Agent accepted a steer, but a successor owns the queue by the time
// the acknowledgement is saved. Only the local observer should stop.
func TestJoinedSteerLosesFenceDuringAcknowledgement(t *testing.T) {
	h := newHarness()
	defer close(h.hold("a"))
	cfg := h.config()
	cfg.Capacity = 4
	var joined, cancelled atomic.Bool
	cfg.CancelTurn = func() { cancelled.Store(true) }
	cfg.SteerTurn = func(_ context.Context, _, item *testItem, claim func(*testItem) bool) SteerResult {
		if !claim(item) {
			return SteerRejected
		}
		return SteerJoined
	}
	cfg.RecordJoined = func(*testItem) { joined.Store(true) }
	cfg.Persist = func(*testItem, bool, []*testItem) error {
		if joined.Load() {
			return ErrQueueReplaced
		}
		return nil
	}
	q := New(cfg)
	for _, id := range []string{"a", "b", "c"} {
		if _, err := q.Enqueue(&testItem{id: id}, nil); err != nil {
			t.Fatal(err)
		}
	}
	waitFor(t, func() bool { return q.Snapshot().Busy })
	q.mu.Lock()
	turn := q.turnCtx
	q.mu.Unlock()
	out, err := q.Steer(t.Context(), "b", nil)
	if err != nil || out != SteerOutcomeJoined || !joined.Load() {
		t.Fatalf("acknowledgement = %v, %v", out, err)
	}
	if !errors.Is(context.Cause(turn), message.ErrExecutionLost) {
		t.Fatalf("local observer ended with %v", context.Cause(turn))
	}
	h.waitIdle(t)
	h.mu.Lock()
	defer h.mu.Unlock()
	if cancelled.Load() || !slices.Equal(h.ran, []string{"a"}) {
		t.Fatalf("native cancel = %v, dispatched = %v", cancelled.Load(), h.ran)
	}
}

// If the final snapshot never commits, recovery still needs the durable
// marker. The local claim must be released without retiring that marker.
func TestTerminalSnapshotOutageYieldsClaimForRecovery(t *testing.T) {
	h := newHarness()
	cfg := h.config()
	var attempts int
	var releases []bool
	cfg.HoldActive = func(*testItem) (func(bool), error) {
		return func(retire bool) { releases = append(releases, retire) }, nil
	}
	cfg.Persist = func(_ *testItem, active bool, waiting []*testItem) error {
		if !active && len(waiting) == 0 {
			attempts++
			return ErrPendingSave
		}
		return nil
	}
	q := New(cfg)
	if _, err := q.Enqueue(&testItem{id: "one"}, nil); err != nil {
		t.Fatal(err)
	}
	h.waitIdle(t)
	if attempts != 3 || !slices.Equal(releases, []bool{false}) || !slices.Equal(h.ran, []string{"one"}) {
		t.Fatalf("final writes = %d, retirements = %v, executed = %v", attempts, releases, h.ran)
	}
}
