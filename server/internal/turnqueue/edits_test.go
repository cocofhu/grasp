package turnqueue

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"gorm.io/gorm"

	"github.com/cocofhu/grasp/internal/config"
	"github.com/cocofhu/grasp/internal/database"
	"github.com/cocofhu/grasp/internal/databasetest"
	turnqueueschema "github.com/cocofhu/grasp/internal/turnqueue/schema"
)

func TestForwardEdit(t *testing.T) {
	t.Run("sqlite", func(t *testing.T) { checkForwardEdit(t, databasetest.TemporarySQLite(t)) })
	for driver, dsn := range map[config.DatabaseDriver]func(*testing.T) string{
		config.DatabaseDriverMySQL:    databasetest.MySQLDSN,
		config.DatabaseDriverPostgres: databasetest.PostgresDSN,
	} {
		t.Run(string(driver), func(t *testing.T) {
			db, err := databasetest.OpenWithFiles(config.DatabaseConfig{Driver: driver, DSN: dsn(t)}, t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = database.Close(db) })
			checkForwardEdit(t, db)
		})
	}
}

type editTurn struct{ ID, Claim string }

func checkForwardEdit(t *testing.T, db *gorm.DB) {
	t.Helper()
	store := NewPendingStore(db)
	writer := store.Fenced()
	peer := NewPendingStore(db)
	gate := make(chan struct{})
	queue := New(Config[*editTurn]{
		View:    func(turn *editTurn) ItemView { return ItemView{ID: turn.ID} },
		Persist: Persister(writer, "session", func(turn *editTurn) string { return turn.ID }),
		Execute: func(ctx context.Context, _ *editTurn) (bool, error) { <-gate; return false, nil },
		Publish: func(string, map[string]any) {},
	})
	defer func() { close(gate); waitFor(t, queue.Idle) }()
	stop := queue.ServeEdits(store, "session", "active", func(turn *editTurn) string { return turn.Claim })
	defer stop()
	for _, id := range []string{"active", "one", "two"} {
		if _, err := queue.Enqueue(&editTurn{ID: id, Claim: id}, nil); err != nil {
			t.Fatal(err)
		}
		if id == "active" {
			waitFor(t, func() bool { _, ok := queue.Active(); return ok })
		}
	}
	if _, err := peer.ForwardEdit(t.Context(), "session", EditReorder, []string{"two", "one"}); err != nil {
		t.Fatal(err)
	}
	if saved, err := peer.ReadQueue(t.Context(), "session", false); err != nil || len(saved) != 3 || saved[1].ID != "two" {
		t.Fatalf("order %v: %v", saved, err)
	}
	if _, err := peer.ForwardEdit(t.Context(), "session", EditRemove, []string{"two"}); err != nil {
		t.Fatal(err)
	}
	if _, err := peer.ForwardEdit(t.Context(), "session", EditSteer, []string{"active"}); !errors.Is(err, ErrItemActive) {
		t.Fatal(err)
	}
	if _, err := peer.ForwardEdit(t.Context(), "session", EditRemove, []string{"active"}); !errors.Is(err, ErrRemoveActive) {
		t.Fatal(err)
	}
	saved, err := peer.ReadQueue(t.Context(), "session", true)
	if err != nil || len(saved) != 2 || saved[1].ID != "one" {
		t.Fatalf("withdrawal %v: %v", saved, err)
	}
	// A replacement with the same IDs fences a still-live worker.
	saved[0].Payload = []byte(`{"ID":"active","Claim":"replacement"}`)
	if err := peer.Save("session", saved); err != nil {
		t.Fatal(err)
	}
	edit := turnqueueschema.ChatQueueEdit{ID: "late", SessionID: "session", Claim: "active", Action: int(EditRemove), ItemIDs: []string{"one"}, ExpiresAt: time.Now().Add(editWindow).UnixMilli()}
	if err := db.Create(&edit).Error; err != nil {
		t.Fatal(err)
	}
	if _, err := peer.waitEdit(t.Context(), edit, "active"); !errors.Is(err, ErrQueueReplaced) {
		t.Fatal("stale edit", err)
	}
	if !peer.matches("session", saved) {
		t.Fatal("replacement queue changed")
	}
}

func TestEditCannotFollowWorkerToAnotherTurn(t *testing.T) {
	h := newHarness()
	h.hold("a")
	h.hold("b")
	queue := New(h.config())
	defer func() { queue.Cancel(true); h.waitIdle(t) }()
	if _, err := queue.Enqueue(&testItem{id: "a"}, nil); err != nil {
		t.Fatal(err)
	}
	waitFor(t, func() bool { return queue.Snapshot().Busy })
	for _, id := range []string{"b", "c"} {
		if _, err := queue.Enqueue(&testItem{id: id}, nil); err != nil {
			t.Fatal(err)
		}
	}
	active := func(item *testItem) bool { return item.id == "a" }
	if !queue.CancelActive("a", false) {
		t.Fatal("cancel a")
	}
	waitFor(t, func() bool { item, ok := queue.Active(); return ok && item.id == "b" })
	if err := queue.remove(t.Context(), "c", active); !errors.Is(err, ErrQueueReplaced) {
		t.Fatal(err)
	}
	if err := queue.reorder(t.Context(), []string{"c"}, active); !errors.Is(err, ErrQueueReplaced) {
		t.Fatal(err)
	}
	if _, err := queue.steer(t.Context(), "c", active); !errors.Is(err, ErrQueueReplaced) {
		t.Fatal(err)
	}
	if queue.CancelRequested() || queue.Snapshot().Waiting != 1 {
		t.Fatal("late edit changed next turn")
	}
}

func TestForwardEditRequiresAnActiveClaim(t *testing.T) {
	store := NewPendingStore(databasetest.TemporarySQLite(t))
	edit := func(ctx context.Context, ids ...string) error {
		_, err := store.ForwardEdit(ctx, "chat", EditRemove, ids)
		return err
	}
	if err := edit(t.Context()); !errors.Is(err, ErrItemIDRequired) {
		t.Fatal(err)
	}
	if err := edit(t.Context(), "unknown"); !errors.Is(err, ErrNotFound) {
		t.Fatal(err)
	}
	if _, err := store.ForwardEdit(t.Context(), "chat", EditReorder, nil); err != nil {
		t.Fatal(err)
	}
	row := PendingTurn{ID: "queued", Payload: []byte("{}")}
	if err := store.Save("chat", []PendingTurn{row}); err != nil {
		t.Fatal(err)
	}
	if err := edit(t.Context(), "queued"); !errors.Is(err, ErrQueueReplaced) {
		t.Fatal(err)
	}
	if _, err := store.activeClaim(t.Context(), "chat", "queued"); !errors.Is(err, ErrQueueReplaced) {
		t.Fatal(err)
	}
	for _, payload := range []string{"{}", "not-json"} {
		if err := store.Save("chat", []PendingTurn{{ID: "head", Started: true, Payload: []byte(payload)}, row}); err != nil {
			t.Fatal(err)
		}
		if err := edit(t.Context(), "queued"); err == nil || errors.Is(err, ErrNotFound) {
			t.Fatalf("invalid claim: %v", err)
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if err := edit(ctx, "queued"); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}

func TestUndeliverableEditExpiresWithoutChangingFIFO(t *testing.T) {
	db := databasetest.TemporarySQLite(t)
	peer := NewPendingStore(db)
	items := []PendingTurn{{ID: "head", Started: true, Payload: []byte(`{"ID":"head","Claim":"offline"}`)}, {ID: "waiter", Payload: []byte("{}")}}
	if err := peer.Save("chat", items); err != nil {
		t.Fatal(err)
	}
	// An abandoned request is never delivered, even if its worker returns.
	stale := turnqueueschema.ChatQueueEdit{ID: "old", SessionID: "chat", Claim: "offline", Action: int(EditSteer), ItemIDs: []string{"waiter"}, ExpiresAt: time.Now().Add(-48 * time.Hour).UnixMilli()}
	if err := db.Create(&stale).Error; err != nil {
		t.Fatal(err)
	}
	peer.edits.takeEdit(t.Context(), db, &editWorker{apply: func(context.Context, turnqueueschema.ChatQueueEdit) (SteerOutcome, error) {
		t.Error("started expired edit")
		return SteerOutcomeJoined, nil
	}}, stale)
	_, err := peer.ForwardEdit(t.Context(), "chat", EditReorder, []string{"waiter"})
	if !errors.Is(err, ErrQueueReplaced) {
		t.Fatalf("offline owner: %v", err)
	}
	check := func(want int64) bool {
		var count int64
		return db.Model(&turnqueueschema.ChatQueueEdit{}).Count(&count).Error == nil && count == want
	}
	if !check(0) {
		t.Fatal("expired edit retained")
	}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	done := make(chan error, 1)
	go func() {
		_, err := peer.ForwardEdit(ctx, "chat", EditSteer, []string{"waiter"})
		done <- err
	}()
	waitFor(t, func() bool { return check(1) })
	cancel()
	if err := <-done; !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	if !check(0) || !peer.matches("chat", items) {
		t.Fatal("cancelled request survived or changed queue")
	}
}

func TestTakenSteerRetiresWithItsClaim(t *testing.T) {
	db := databasetest.TemporarySQLite(t)
	store := NewPendingStore(db)
	edit := turnqueueschema.ChatQueueEdit{ID: "edit", SessionID: "chat", Claim: "old", Action: int(EditSteer), ItemIDs: []string{"waiter"}, Taken: true, ExpiresAt: time.Now().Add(-time.Second).UnixMilli()}
	if _, err := store.waitEdit(t.Context(), edit, "head"); !errors.Is(err, ErrQueueReplaced) {
		t.Fatal(err)
	}
	if err := db.Create(&edit).Error; err != nil {
		t.Fatal(err)
	}
	if _, err := store.waitEdit(t.Context(), edit, "head"); !errors.Is(err, ErrQueueReplaced) {
		t.Fatal(err)
	}
	if err := store.Save("chat", []PendingTurn{{ID: "head", Started: true, Payload: []byte(`{"ID":"head","Claim":"old"}`)}}); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 250*time.Millisecond)
	defer cancel()
	if _, err := store.waitEdit(ctx, edit, "head"); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatal(err)
	}
}

// A remote waiter can disconnect while the owner is still delivering a steer.
// Process shutdown must stop that delivery, drain its acknowledgement and
// leave the active Agent turn alone.
func TestShutdownDrainsRemoteSteer(t *testing.T) {
	for _, result := range []SteerResult{SteerJoined, SteerUnconfirmed} {
		name := "unconfirmed"
		if result == SteerJoined {
			name = "acknowledged"
		}
		t.Run(name, func(t *testing.T) { checkShutdownDuringSteer(t, result) })
	}
}

func checkShutdownDuringSteer(t *testing.T, result SteerResult) {
	t.Helper()
	db := databasetest.TemporarySQLite(t)
	store := NewPendingStore(db)
	peer := NewPendingStore(db)
	gate, offered, cancelled, release := make(chan struct{}), make(chan struct{}), make(chan struct{}), make(chan struct{})
	queue := New(Config[*editTurn]{
		View:    func(q *editTurn) ItemView { return ItemView{ID: q.ID} },
		Persist: Persister(store.Fenced(), "session", func(q *editTurn) string { return q.ID }),
		Execute: func(ctx context.Context, q *editTurn) (bool, error) {
			if q.ID != "active" {
				t.Errorf("replayed steer %q", q.ID)
			}
			<-gate
			if ctx.Err() != nil {
				t.Error("draining edits cancelled the active turn")
			}
			return false, nil
		},
		Publish: func(string, map[string]any) {},
		SteerTurn: func(ctx context.Context, _, q *editTurn, claim func(*editTurn) bool) SteerResult {
			if !claim(q) {
				t.Error("could not claim steer")
				return SteerDeferred
			}
			close(offered)
			<-ctx.Done()
			close(cancelled)
			<-release
			return result
		},
	})
	defer func() { close(gate); waitFor(t, queue.Idle) }()
	defer store.StopEdits()
	unblock := sync.OnceFunc(func() { close(release) })
	defer unblock()
	owner := func(q *editTurn) string { return q.Claim }
	unregister := queue.ServeEdits(store, "session", "active", owner)
	defer unregister()
	for _, id := range []string{"active", "waiter"} {
		if _, err := queue.Enqueue(&editTurn{ID: id, Claim: id}, nil); err != nil {
			t.Fatal(err)
		}
	}
	waitFor(t, func() bool { return queue.Snapshot().Waiting == 1 })
	response := make(chan error, 1)
	go func() {
		out, err := peer.ForwardEdit(t.Context(), "session", EditSteer, []string{"waiter"})
		if result == SteerJoined && out != SteerOutcomeJoined {
			err = errors.New("lost acknowledgement")
		}
		response <- err
	}()
	waitFor(t, func() bool { return editSignalReceived(offered) })
	stopped := make(chan struct{})
	go func() { store.Fenced().StopEdits(); close(stopped) }()
	waitFor(t, func() bool { return editSignalReceived(cancelled) })
	if editSignalReceived(stopped) {
		t.Fatal("stop returned before the delivery settled")
	}
	unblock()
	waitFor(t, func() bool { return editSignalReceived(stopped) })
	select {
	case err := <-response:
		if result == SteerJoined && err != nil || result != SteerJoined && !errors.Is(err, ErrQueueReplaced) {
			t.Fatalf("reply: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("missing edit result")
	}
	if pending := queue.View().Pending; len(pending) != 0 {
		t.Fatal("a claimed steer would be replayed")
	}
	saved, err := store.ReadQueue(t.Context(), "session", false)
	want := 1
	if result != SteerJoined {
		want = 2
	}
	if err != nil || len(saved) != want || saved[0].ID != "active" {
		t.Fatalf("stored queue: %v %v", saved, err)
	}
	stop := queue.ServeEdits(store, "session", "active", owner)
	defer stop()
	if len(store.edits.workers) != 0 {
		t.Fatal("registered a new worker during shutdown")
	}
}

func editSignalReceived(done <-chan struct{}) bool {
	select {
	case <-done:
		return true
	default:
		return false
	}
}

func TestShutdownWhileWaitingForLocalSteer(t *testing.T) {
	db := databasetest.TemporarySQLite(t)
	store := NewPendingStore(db)
	hold := make(chan struct{})
	queue := New(Config[*editTurn]{
		View:    func(q *editTurn) ItemView { return ItemView{ID: q.ID} },
		Execute: func(ctx context.Context, q *editTurn) (bool, error) { <-hold; return false, nil },
		Publish: func(string, map[string]any) {},
		SteerTurn: func(context.Context, *editTurn, *editTurn, func(*editTurn) bool) SteerResult {
			t.Error("unexpected steer")
			return SteerJoined
		},
	})
	defer func() { close(hold); waitFor(t, queue.Idle) }()
	defer store.StopEdits()
	unregister := queue.ServeEdits(store, "session", "active", func(q *editTurn) string { return q.Claim })
	defer unregister()
	for _, id := range []string{"active", "waiter"} {
		if _, err := queue.Enqueue(&editTurn{ID: id, Claim: id}, nil); err != nil {
			t.Fatal(err)
		}
	}
	waitFor(t, func() bool { return queue.Snapshot().Waiting == 1 })
	// A local steer can hold the gate for a whole Agent turn.
	queue.transitionMu.Lock()
	defer queue.transitionMu.Unlock()
	edit := turnqueueschema.ChatQueueEdit{ID: "blocked", SessionID: "session", Claim: "active", Action: int(EditSteer), ItemIDs: []string{"waiter"}, ExpiresAt: time.Now().Add(time.Minute).UnixMilli()}
	if err := db.Create(&edit).Error; err != nil {
		t.Fatal(err)
	}
	waitFor(t, func() bool { return len(queue.View().SteerMarks) == 1 })
	stopped := make(chan struct{})
	go func() { store.StopEdits(); close(stopped) }()
	select {
	case <-stopped:
	case <-time.After(2 * time.Second):
		t.Fatal("shutdown blocked on an unrelated local turn")
	}
	if err := db.Take(&edit, "id = ?", edit.ID).Error; err != nil || !edit.Done || edit.Applied {
		t.Fatalf("blocked edit: %+v %v", edit, err)
	}
	if v := queue.View(); len(v.SteerMarks) != 0 || len(v.Pending) != 1 {
		t.Fatalf("cancelled edit changed queue: %+v", v)
	}
}
