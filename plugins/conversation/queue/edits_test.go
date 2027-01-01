package turnqueue

import (
	"context"
	"errors"
	"net/http"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/cocofhu/grasp/internal/databasetest"
	apperr "github.com/cocofhu/grasp/kernel/errors"
	conversationcodes "github.com/cocofhu/grasp/plugins/conversation/api/errcodes"
	turnqueueschema "github.com/cocofhu/grasp/plugins/conversation/queue/schema"
	"github.com/cocofhu/grasp/plugins/storage/database"
	config "github.com/cocofhu/grasp/plugins/storage/settings"
)

// The native SQLite clock stays on real UTC while synctest moves the Go
// process decades either side of it. Both directions exceed editWindow.
func TestForwardEditClockSkew(t *testing.T) {
	for _, offset := range []time.Duration{0, 50 * 365 * 24 * time.Hour} {
		t.Run(offset.String(), func(t *testing.T) {
			db := databasetest.TemporarySQLite(t)
			synctest.Test(t, func(t *testing.T) {
				time.Sleep(offset)
				checkForwardEdit(t, db)
			})
		})
	}
}

func TestForwardEdit(t *testing.T) {
	testQueueStores(t, checkForwardEdit)
}

func testQueueStores(t *testing.T, check func(*testing.T, *gorm.DB)) {
	t.Helper()
	t.Run("sqlite", func(t *testing.T) { check(t, databasetest.TemporarySQLite(t)) })
	testServerStores(t, check)
}
func testServerStores(t *testing.T, check func(*testing.T, *gorm.DB)) {
	t.Helper()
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
			check(t, db)
		})
	}
}

type editTurn struct{ ID, Claim string }

func checkForwardEdit(t *testing.T, db *gorm.DB) {
	t.Helper()
	store := NewPendingStore(db)
	defer store.StopEdits()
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
	idle := SteerAdmission{}
	if _, err := peer.ForwardEdit(t.Context(), "session", EditSteer, []string{"one"}, &idle); !errors.Is(err, ErrQueueReplaced) {
		t.Fatalf("inline steer followed a new activation: %v", err)
	}
	if _, err := peer.ForwardEdit(t.Context(), "session", EditReorder, []string{"two", "one"}, nil); err != nil {
		t.Fatal(err)
	}
	if saved, err := peer.ReadQueue(t.Context(), "session", false); err != nil || len(saved) != 3 || saved[1].ID != "two" {
		t.Fatalf("order %v: %v", saved, err)
	}
	if _, err := peer.ForwardEdit(t.Context(), "session", EditRemove, []string{"two"}, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := peer.ForwardEdit(t.Context(), "session", EditSteer, []string{"active"}, nil); !errors.Is(err, ErrItemActive) {
		t.Fatal(err)
	}
	if _, err := peer.ForwardEdit(t.Context(), "session", EditRemove, []string{"active"}, nil); !errors.Is(err, ErrRemoveActive) {
		t.Fatal(err)
	}
	saved, err := peer.ReadQueue(t.Context(), "session", true)
	if err != nil || len(saved) != 2 || saved[1].ID != "one" {
		t.Fatalf("withdrawal %v: %v", saved, err)
	}
	// A replacement with the same IDs fences a still-live worker.
	saved[0].Payload = []byte(`{"ID":"active","Claim":"replacement"}`)
	if err := peer.Save("session", saved); !errors.Is(err, ErrQueueReplaced) {
		t.Fatalf("peer displaced live owner: %v", err)
	}
	if err := writer.Relinquish(t.Context(), "session", "active"); err != nil {
		t.Fatal(err)
	}
	if err := peer.Save("session", saved); err != nil {
		t.Fatal(err)
	}
	now, err := databaseMillis(db)
	if err != nil {
		t.Fatal(err)
	}
	edit := turnqueueschema.ChatQueueEdit{ID: "late", SessionID: "session", Claim: "active", Action: int(EditRemove), ItemIDs: []string{"one"}, ExpiresAt: now + editWindow.Milliseconds()}
	if err := db.Create(&edit).Error; err != nil {
		t.Fatal(err)
	}
	if _, err := peer.waitEdit(t.Context(), edit, "active", ""); !errors.Is(err, ErrQueueReplaced) {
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
	active := func(item *testItem) error {
		if item.id != "a" {
			return ErrQueueReplaced
		}
		return nil
	}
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
	if _, err := queue.Steer(t.Context(), "c", editGuard[*testItem](active).check); !errors.Is(err, ErrQueueReplaced) {
		t.Fatal(err)
	}
	if queue.CancelRequested() || queue.Snapshot().Waiting != 1 {
		t.Fatal("late edit changed next turn")
	}
}

func TestForwardEditRequiresAnActiveClaim(t *testing.T) {
	store := NewPendingStore(databasetest.TemporarySQLite(t))
	edit := func(ctx context.Context, ids ...string) error {
		_, err := store.ForwardEdit(ctx, "chat", EditRemove, ids, nil)
		return err
	}
	if err := edit(t.Context()); !errors.Is(err, ErrItemIDRequired) {
		t.Fatal(err)
	}
	if err := edit(t.Context(), "unknown"); !errors.Is(err, ErrNotFound) {
		t.Fatal(err)
	}
	if _, err := store.ForwardEdit(t.Context(), "chat", EditReorder, nil, nil); err != nil {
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
	_, err := peer.ForwardEdit(t.Context(), "chat", EditReorder, []string{"waiter"}, nil)
	if !errors.Is(err, ErrEditExpired) {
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
		_, err := peer.ForwardEdit(ctx, "chat", EditSteer, []string{"waiter"}, nil)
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
	if _, err := store.waitEdit(t.Context(), edit, "head", ""); !errors.Is(err, ErrSteerUnconfirmed) {
		t.Fatal(err)
	}
	if err := db.Create(&edit).Error; err != nil {
		t.Fatal(err)
	}
	if _, err := store.waitEdit(t.Context(), edit, "head", ""); !errors.Is(err, ErrSteerUnconfirmed) {
		t.Fatal(err)
	}
	if err := store.Save("chat", []PendingTurn{{ID: "head", Started: true, Payload: []byte(`{"ID":"head","Claim":"old"}`)}}); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 250*time.Millisecond)
	defer cancel()
	if _, err := store.waitEdit(ctx, edit, "head", ""); !errors.Is(err, context.DeadlineExceeded) {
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
		out, err := peer.ForwardEdit(t.Context(), "session", EditSteer, []string{"waiter"}, nil)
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
		if result == SteerJoined && err != nil || result != SteerJoined && !errors.Is(err, ErrSteerUnconfirmed) {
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
	if err := db.Take(&edit, "id = ?", edit.ID).Error; err != nil || !edit.Done || edit.ErrorCode == "" {
		t.Fatalf("blocked edit: %+v %v", edit, err)
	}
	if v := queue.View(); len(v.SteerMarks) != 0 || len(v.Pending) != 1 {
		t.Fatalf("cancelled edit changed queue: %+v", v)
	}
}

func TestEditFailuresAreBoundedAndRoundTrip(t *testing.T) {
	private := errors.New("private worker detail")
	for _, err := range []error{ErrQueueFull, ErrItemActive, ErrRemoveActive, ErrItemIDRequired, ErrItemIDsRequired,
		ErrNotFound, ErrItemCountMismatch, ErrDuplicateItemID, ErrPendingSave, ErrQueueReplaced, ErrEditExpired, ErrSteerUnconfirmed} {
		code := editErrorCode(errors.Join(private, err))
		if got := editError(code); !errors.Is(got, err) || errors.Is(got, private) {
			t.Fatalf("%v round trip as %q: %v", err, code, got)
		}
	}
	for code, status := range map[apperr.Code]int{
		conversationcodes.SessionBusy:         http.StatusConflict,
		conversationcodes.WorkspaceRecovering: http.StatusConflict,
		apperr.RequestConflict:                http.StatusConflict,
		conversationcodes.SessionRecovering:   http.StatusServiceUnavailable,
	} {
		err := apperr.Wrap(private, status, code, private.Error(), map[string]any{"detail": private})
		encoded := editErrorCode(err)
		app, ok := errors.AsType[*apperr.Error](editError(encoded))
		if !ok || encoded != string(code) || app.Code != code || app.Status != status || app.Error() == private.Error() || app.Params != nil || errors.Is(app, private) {
			t.Fatalf("%v round trip as %q: %v", code, encoded, app)
		}
	}
	for _, err := range []error{private, apperr.New(http.StatusForbidden, apperr.AccessDenied, private.Error(), nil)} {
		if code := editErrorCode(err); code != "unknown" || !errors.Is(editError(code), errEditUnknown) {
			t.Fatalf("unexpected public failure: %q", code)
		}
	}
	if !errors.Is(editError("unrecognized"), errEditUnknown) {
		t.Fatal("unrecognized code must not be retried or treated as success")
	}
}

// If a request was never taken, only a changed owner can make a reroute
// safe. A worker that took the request may already have committed it.
func TestEditDeadlineAfterOwnershipChange(t *testing.T) {
	db := databasetest.TemporarySQLite(t)
	store := NewPendingStore(db)
	for _, tc := range []struct {
		id    string
		taken bool
		want  error
	}{
		{"unclaimed", false, ErrQueueReplaced},
		{"in-flight", true, errEditUnknown},
	} {
		edit := turnqueueschema.ChatQueueEdit{
			ID: tc.id, SessionID: "session", Claim: "old", Action: int(editAppend),
			Taken: tc.taken, ExpiresAt: time.Now().Add(-time.Second).UnixMilli(),
		}
		if err := db.Create(&edit).Error; err != nil {
			t.Fatal(err)
		}
		if _, err := store.waitEdit(t.Context(), edit, "head", ""); !errors.Is(err, tc.want) {
			t.Fatalf("%s: %v", tc.id, err)
		}
	}
}

func TestForwardedEditPreservesRejectionAndOwner(t *testing.T) {
	db := databasetest.TemporarySQLite(t)
	owner, peer := NewPendingStore(db), NewPendingStore(db)
	defer owner.StopEdits()
	ctx := t.Context()
	input := forwardedTurn{ID: "second", Claim: "second", Request: "request"}
	rejected := apperr.New(http.StatusConflict, apperr.RequestConflict, "private worker detail", nil)
	queue, _ := forwardQueue(t, owner, func([]byte) (forwardedTurn, Admit[forwardedTurn], error) {
		return input, func(forwardedTurn, bool, []forwardedTurn) error { return rejected }, nil
	})
	stop := queue.ServeEdits(owner, "session", "claim", func(item forwardedTurn) string { return item.Claim })
	defer stop()
	owner.edits.mu.Lock()
	worker := owner.edits.workers["claim"]
	owner.edits.mu.Unlock()
	expired := turnqueueschema.ChatQueueEdit{Action: int(editClose), ItemIDs: []string{"first"}, ExpiresAt: time.Now().Add(-time.Second).UnixMilli()}
	if _, err := worker.apply(ctx, expired); !errors.Is(err, ErrEditExpired) {
		t.Fatalf("edit expired while awaiting the mutation lock: %v", err)
	}
	_, remote, err := peer.ForwardAdmission(ctx, "session", input, func() ([]byte, error) { return []byte("{}"), nil })
	app, ok := errors.AsType[*apperr.Error](err)
	if !remote || !ok || app.Code != rejected.Code || app.Status != rejected.Status || app.Msg == rejected.Msg {
		t.Fatalf("forwarded rejection: %+v, remote=%v", err, remote)
	}
	if err := peer.ForwardClose(ctx, "session", "wrong", "claim"); !errors.Is(err, ErrQueueReplaced) {
		t.Fatalf("stale cancellation: %v", err)
	}
	if queue.CancelRequested() || queue.Snapshot().Waiting != 0 {
		t.Fatal("rejected edit changed the active turn or FIFO")
	}
	if err := peer.ForwardClose(ctx, "session", "first", "claim"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, queue.Idle)
}

// A read can start before the deadline and return after the worker has
// taken the edit. Only a successful conditional withdrawal proves expiry.
func TestEditExpiryDoesNotDiscardConcurrentReply(t *testing.T) {
	db := databasetest.TemporarySQLite(t)
	peer := NewPendingStore(db)
	edit := turnqueueschema.ChatQueueEdit{ID: "reply", SessionID: "session", Claim: "first", Action: int(editAppend), ExpiresAt: time.Now().Add(-time.Second).UnixMilli()}
	if err := db.Create(&edit).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Callback().Query().After("gorm:query").Register("test:take_after_read", func(tx *gorm.DB) {
		row, ok := tx.Statement.Dest.(*turnqueueschema.ChatQueueEdit)
		if !ok || row.Taken {
			return
		}
		if err := db.Model(&edit).Updates(map[string]any{"taken": true, "done": true, "error_code": editErrorCode(ErrQueueFull)}).Error; err != nil {
			t.Fatal(err)
		}
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := peer.waitEdit(t.Context(), edit, "head", ""); !errors.Is(err, ErrQueueFull) {
		t.Fatalf("lost concurrent rejection: %v", err)
	}
}

func TestStaleWorkerRejectsEditsEvenIfTurnIDMatches(t *testing.T) {
	owner := NewPendingStore(databasetest.TemporarySQLite(t))
	defer owner.StopEdits()
	queue, _ := forwardQueue(t, owner, nil)
	stop := queue.ServeEdits(owner, "session", "old", func(item forwardedTurn) string { return item.Claim })
	defer stop()
	owner.edits.mu.Lock()
	worker := owner.edits.workers["old"]
	owner.edits.mu.Unlock()

	ctx := t.Context()
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	edit := turnqueueschema.ChatQueueEdit{Action: int(editClose), ItemIDs: []string{"first"}, ExpiresAt: time.Now().Add(editWindow).UnixMilli()}
	if _, err := worker.apply(canceled, edit); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	if _, err := worker.apply(ctx, edit); !errors.Is(err, ErrQueueReplaced) {
		t.Fatal(err)
	}
	malformed := edit
	malformed.Action = -1
	if _, err := worker.apply(ctx, malformed); !errors.Is(err, errEditUnknown) {
		t.Fatal(err)
	}
	malformed.Action = int(EditReorder)
	malformed.ItemIDs = nil
	if _, err := worker.apply(ctx, malformed); !errors.Is(err, ErrItemIDsRequired) {
		t.Fatal(err)
	}
	if queue.CancelRequested() {
		t.Fatal("stale worker cancelled a new activation")
	}
	queue.Cancel(true)
	waitFor(t, queue.Idle)
	if worker.waiting() {
		t.Fatal("idle worker still accepting edits")
	}
	if _, err := worker.apply(ctx, edit); !errors.Is(err, ErrQueueReplaced) {
		t.Fatal(err)
	}
}

func TestLeaseClockAfterLockWait(t *testing.T) {
	testServerStores(t, func(t *testing.T, db *gorm.DB) {
		const key = "held"
		base, err := OpenPendingStore(db, func() int { return 1 })
		if err != nil {
			t.Fatal(err)
		}
		p := base.Fenced()
		if err := p.Save(key, executionHead("owner")); err != nil {
			t.Fatal(err)
		}
		for _, publish := range []bool{true, false} {
			checkLeaseWait(t, db, key, p, publish)
		}
	})
}

func checkLeaseWait(t *testing.T, db *gorm.DB, key string, p *PendingStore, publish bool) {
	t.Helper()
	// Hold the row without updating it. Postgres can otherwise recheck
	// the predicate on the new tuple, masking the stale statement.
	if err := execution(db, key).UpdateColumn("expires_at", gorm.Expr(clockMillis(db)+" + 650")).Error; err != nil {
		t.Fatal(err)
	}
	tx := db.Begin()
	if tx.Error != nil {
		t.Fatal(tx.Error)
	}
	defer tx.Rollback()
	if err := execution(tx, key).Clauses(clause.Locking{Strength: "UPDATE"}).Take(&turnqueueschema.ChatExecution{}).Error; err != nil {
		t.Fatal(err)
	}
	result := make(chan error, 1)
	go func() {
		if publish {
			j := journal{store: p, key: key}
			result <- j.append(t.Context(), &Event{}, KeepAppend)
			return
		}
		result <- p.renew(t.Context(), key, "owner", 1)
	}()
	var elapsed bool
	for !elapsed {
		if err := execution(tx, key).Select("expires_at <= " + clockMillis(tx)).Scan(&elapsed).Error; err != nil {
			t.Fatal(err)
		}
		if !elapsed {
			time.Sleep(20 * time.Millisecond)
		}
	}
	if !publish {
		peer := NewPendingStore(db).Fenced()
		head := executionHead("other")
		head[0].ID = "other-turn"
		if err := peer.Save("other-session", head); err != nil {
			t.Fatal(err)
		}
	}
	if err := tx.Commit().Error; err != nil {
		t.Fatal(err)
	}
	if err := <-result; !errors.Is(err, ErrQueueReplaced) {
		t.Errorf("accepted expired lease after lock wait (publish=%v): %v", publish, err)
	}
}

func TestTakenInlineEditReadsOnlyItsOwnReceipt(t *testing.T) {
	db := databasetest.TemporarySQLite(t)
	store := NewPendingStore(db)
	edit := turnqueueschema.ChatQueueEdit{ID: "taken", SessionID: "chat", Taken: true, Action: int(EditSteer), ItemIDs: []string{"item"}, ExpiresAt: time.Now().Add(time.Minute).UnixMilli()}
	if err := db.Create(&edit).Error; err != nil {
		t.Fatal(err)
	}
	receipt := turnqueueschema.ChatReceipt{SessionID: "chat", RequestID: "req", TurnID: "item", SteerOutcome: string(SteerOutcomeJoined)}
	if err := db.Create(&receipt).Error; err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), time.Second)
	defer cancel()
	if out, err := store.waitEdit(ctx, edit, "active", "req"); err != nil || out != SteerOutcomeJoined {
		t.Fatalf("lost reply: %q %v", out, err)
	}
	manual, stop := context.WithTimeout(t.Context(), 100*time.Millisecond)
	defer stop()
	if _, err := store.waitEdit(manual, edit, "active", ""); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("manual steer reused an old receipt: %v", err)
	}
}
