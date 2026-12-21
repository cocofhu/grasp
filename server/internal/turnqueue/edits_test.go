package turnqueue

import (
	"context"
	"errors"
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
	if err := queue.remove("c", active); !errors.Is(err, ErrQueueReplaced) {
		t.Fatal(err)
	}
	if err := queue.reorder([]string{"c"}, active); !errors.Is(err, ErrQueueReplaced) {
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
	items := []PendingTurn{{ID: "head", Started: true, Payload: []byte(`{"Claim":"offline"}`)}, {ID: "waiter", Payload: []byte("{}")}}
	if err := peer.Save("chat", items); err != nil {
		t.Fatal(err)
	}
	// An abandoned request is never delivered, even if its worker returns.
	stale := turnqueueschema.ChatQueueEdit{ID: "old", SessionID: "chat", Claim: "offline", Action: int(EditSteer), ItemIDs: []string{"waiter"}, ExpiresAt: time.Now().Add(-48 * time.Hour).UnixMilli()}
	if err := db.Create(&stale).Error; err != nil {
		t.Fatal(err)
	}
	takeEdit(db, &editWorker{apply: func(turnqueueschema.ChatQueueEdit) (SteerOutcome, error) {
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
	if err := store.Save("chat", []PendingTurn{{ID: "head", Started: true, Payload: []byte(`{"Claim":"old"}`)}}); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 250*time.Millisecond)
	defer cancel()
	if _, err := store.waitEdit(ctx, edit, "head"); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatal(err)
	}
}
