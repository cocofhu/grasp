package turnqueue

import (
	"context"
	"errors"
	"slices"
	"sync"
	"sync/atomic"
	"testing"

	"gorm.io/gorm"

	turnqueueschema "github.com/cocofhu/grasp/plugins/conversation/queue/schema"
	"github.com/cocofhu/grasp/plugins/conversation/records/api"
	conversationturn "github.com/cocofhu/grasp/plugins/conversation/records/api/turn"
)

type cancelInput struct {
	ID, Claim      string
	CancelOnResume bool
}

func TestCancelTurnWorker(t *testing.T) {
	testServerStores(t, checkCancelTurnWorker)
}

type cancelWorker struct {
	queue         *Session[cancelInput]
	ran           []string
	next, release func()
	calls, marks  atomic.Int32
}

func startCancelWorker(t *testing.T, owner *PendingStore) *cancelWorker {
	t.Helper()
	// Keep A draining after the interrupt, then hold B while old controls arrive.
	drain, finish := make(chan struct{}), make(chan struct{})
	next := sync.OnceFunc(func() { close(drain) })
	release := sync.OnceFunc(func() { close(finish) })
	probe := &cancelWorker{next: next, release: release}
	save := Persister(owner, "chat", func(item cancelInput) string { return item.ID })
	queue := New(Config[cancelInput]{
		View:    func(item cancelInput) ItemView { return ItemView{ID: item.ID} },
		Publish: func(string, map[string]any) {},
		MarkCancel: func(item cancelInput) (cancelInput, bool) {
			item.CancelOnResume = true
			return item, true
		},
		Persist: func(item cancelInput, busy bool, tail []cancelInput) error {
			if item.CancelOnResume && probe.marks.Add(1) == 1 {
				return ErrPendingSave
			}
			return save(item, busy, tail)
		},
		CancelTurn: func() { probe.calls.Add(1) },
		Execute: func(ctx context.Context, item cancelInput) (bool, error) {
			probe.ran = append(probe.ran, item.ID)
			switch item.ID {
			case "A":
				select {
				case <-ctx.Done():
					<-drain
				case <-t.Context().Done():
					// Let cleanup release a worker even if delivery failed.
				}
			case "B":
				select {
				case <-finish:
				case <-ctx.Done():
					t.Error("late stop interrupted B")
				}
			}
			return false, ctx.Err()
		},
	})
	t.Cleanup(func() {
		next()
		release()
		waitFor(t, queue.Idle)
	})
	for _, id := range []string{"A", "B", "C"} {
		if _, err := queue.Enqueue(cancelInput{ID: id, Claim: "owner-" + id}, nil); err != nil {
			t.Fatal(err)
		}
	}
	waitFor(t, func() bool { return queue.Snapshot().Busy })
	for _, id := range []string{"A", "B"} {
		t.Cleanup(queue.ServeEdits(owner, "chat", "owner-"+id, func(item cancelInput) string { return item.Claim }))
	}
	probe.queue = queue
	return probe
}

func checkCancelTurnWorker(t *testing.T, db *gorm.DB) {
	ctx := t.Context()
	owner, peer := NewPendingStore(db).Fenced(), NewPendingStore(db)
	defer owner.StopEdits()
	probe := startCancelWorker(t, owner)
	queue := probe.queue
	before, err := peer.ReadQueue(ctx, "chat", true)
	if err != nil || len(before) != 3 {
		t.Fatal(before, err)
	}
	state, err := peer.CancelTurn(ctx, "chat", "B", "early", func() (CancelTarget, error) {
		entries, err := peer.StartedByID(ctx, "chat", []string{"B"})
		if started, ok := entries["B"]; err != nil || !ok || started {
			t.Fatalf("B must be waiting: %v %v", entries, err)
		}
		return CancelTarget{State: api.TurnQueued}, nil
	})
	if err != nil || state != api.TurnQueued {
		t.Fatalf("waiting decision: %q %v", state, err)
	}
	cancelA := func(control string, want error) {
		t.Helper()
		state, err := peer.CancelTurn(ctx, "chat", "A", control, func() (CancelTarget, error) {
			rows, err := peer.CancelSnapshot(ctx, "chat", "A")
			if err != nil || len(rows) != 3 || rows[1].ID != "B" || rows[2].ID != "C" || rows[1].Payload != nil || rows[2].Payload != nil {
				t.Fatalf("stop snapshot: %+v %v", rows, err)
			}
			return CancelTarget{State: api.TurnActive, Claim: claimOf(rows[0].Payload)}, nil
		})
		if state != api.TurnActive || !errors.Is(err, want) {
			t.Fatalf("stop %s: %q %v, want %v", control, state, err, want)
		}
	}
	cancelA("failed", ErrPendingSave)
	if active, ok := queue.Active(); !ok || active.CancelOnResume || probe.calls.Load() != 0 || queue.CancelRequested() || !peer.matches("chat", before) {
		t.Fatal("failed checkpoint interrupted A or changed the FIFO")
	}
	cancelA("accepted", nil)
	if active, ok := queue.Active(); !ok || !active.CancelOnResume {
		t.Fatal("accepted stop did not mark A for recovery")
	}
	cancelA("also-accepted", nil)
	if !queue.CancelRequested() || probe.calls.Load() != 1 || probe.marks.Load() != 2 || queue.Snapshot().Waiting != 2 {
		t.Fatalf("draining A: calls=%d saves=%d snapshot=%+v", probe.calls.Load(), probe.marks.Load(), queue.Snapshot())
	}
	probe.next()
	waitFor(t, func() bool { active, ok := queue.Active(); return ok && active.ID == "B" })
	replayCancel(t, owner, "chat", "A", "failed", api.TurnActive, ErrPendingSave)
	replayCancel(t, owner, "chat", "A", "accepted", api.TurnActive, nil)
	replayCancel(t, owner, "chat", "B", "early", api.TurnQueued, nil)
	before[1].Started = true
	if probe.calls.Load() != 1 || queue.CancelRequested() || !peer.matches("chat", before[1:]) {
		t.Fatalf("late stop changed B or C: %+v", queue.Snapshot())
	}
	probe.release()
	waitFor(t, queue.Idle)
	if !slices.Equal(probe.ran, []string{"A", "B", "C"}) || !peer.matches("chat", nil) {
		t.Fatalf("unexpected executions or unfinished FIFO: %v", probe.ran)
	}
}

func TestCancelTurnWorkerFences(t *testing.T) {
	testServerStores(t, checkCancelTurnFences)
}

func checkCancelTurnFences(t *testing.T, db *gorm.DB) {
	ctx := t.Context()
	owner, peer := NewPendingStore(db), NewPendingStore(db)
	defer owner.StopEdits()
	queue, _ := forwardQueue(t, owner, nil)
	if _, err := queue.Enqueue(forwardedTurn{ID: "waiting"}, nil); err != nil {
		t.Fatal(err)
	}
	stop := queue.ServeEdits(owner, "session", "claim", func(item forwardedTurn) string { return item.Claim })
	defer stop()
	owner.edits.mu.Lock()
	worker := owner.edits.workers["claim"]
	owner.edits.mu.Unlock()
	now, err := databaseMillis(db)
	if err != nil {
		t.Fatal(err)
	}
	edit := turnqueueschema.ChatQueueEdit{SessionID: "session", Claim: "claim", Action: int(editCancel),
		ID: cancelKey("session", "original"), ExpiresAt: now + editWindow.Milliseconds()}
	for _, ids := range [][]string{{"first"}, {"first", "different"}, {"", "original"}} {
		edit.ItemIDs = ids
		if _, err := worker.apply(ctx, edit); !errors.Is(err, ErrItemIDRequired) {
			t.Fatalf("invalid stop %q: %v", ids, err)
		}
	}
	edit.ItemIDs = []string{"waiting", "original"}
	if _, err := worker.apply(ctx, edit); !errors.Is(err, ErrQueueReplaced) {
		t.Fatalf("wrong turn reached A: %v", err)
	}
	edit.ItemIDs[0], edit.ExpiresAt = "first", now
	if _, err := worker.apply(ctx, edit); !errors.Is(err, ErrEditExpired) {
		t.Fatalf("expired delivery: %v", err)
	}
	if queue.CancelRequested() || queue.Snapshot().Waiting != 1 {
		t.Fatal("rejected delivery changed the FIFO")
	}
	// A successor recovered the same turn while the old process was paused.
	rows, err := peer.ReadQueue(ctx, "session", true)
	if err != nil || len(rows) != 2 {
		t.Fatal(rows, err)
	}
	if err := execution(db, "session").UpdateColumn("expires_at", 0).Error; err != nil {
		t.Fatal(err)
	}
	rows[0].Payload = []byte(`{"ID":"first","Claim":"successor"}`)
	if err := peer.Save("session", rows); err != nil {
		t.Fatal(err)
	}
	state, err := peer.CancelTurn(ctx, "session", "first", "late", func() (CancelTarget, error) {
		return CancelTarget{State: api.TurnActive, Claim: "claim"}, nil
	})
	if state != api.TurnActive || !errors.Is(err, ErrQueueReplaced) {
		t.Fatalf("old activation accepted stop: %q %v", state, err)
	}
	waitFor(t, queue.Idle)
	replayCancel(t, peer, "session", "first", "late", api.TurnActive, ErrQueueReplaced)
	if ok, err := peer.StillOwnsTurn("session", "first", "successor"); err != nil || !ok || !peer.matches("session", rows) {
		t.Fatalf("successor or waiter lost: owned=%v err=%v", ok, err)
	}
}

// A stop for a retired turn must not double as the owner's review decision.
func TestCancelTurnDuringReview(t *testing.T) {
	for _, choice := range []conversationturn.ReviewChoice{conversationturn.ReviewContinue, conversationturn.ReviewCancel} {
		t.Run(string(choice), func(t *testing.T) {
			testServerStores(t, func(t *testing.T, db *gorm.DB) { checkCancelDuringReview(t, db, choice) })
		})
	}
}

func checkCancelDuringReview(t *testing.T, db *gorm.DB, choice conversationturn.ReviewChoice) {
	const key = "chat"
	ctx := t.Context()
	writer, waiters := startReview(t, db, key, "B", "C")
	if err := writer.Save(key, waiters); err != nil {
		t.Fatal(err)
	}
	var discarded []string
	peer := NewPendingStore(db).WithDiscard(func(_ context.Context, _ string, ids []string) error {
		discarded = append(discarded, ids...)
		return nil
	})
	state, err := peer.CancelTurn(ctx, key, "turn", "stop", func() (CancelTarget, error) {
		return CancelTarget{State: api.TurnStopped}, nil
	})
	if err != nil || state != api.TurnStopped {
		t.Fatalf("retired turn: %q %v", state, err)
	}
	if _, err := peer.CancelSnapshot(ctx, key, "B"); !errors.Is(err, ErrQueueReplaced) {
		t.Fatalf("waiting head became a stop target: %v", err)
	}
	view, err := peer.ActionReview(ctx, key)
	if err != nil || view == nil || view.TurnID != "turn" || view.Waiting != 2 || len(view.Actions) != 1 || view.Actions[0].CallID != "original" {
		t.Fatalf("ordinary stop changed review: %+v %v", view, err)
	}
	if len(discarded) != 0 || !writer.matches(key, waiters) {
		t.Fatal("ordinary stop discarded frozen inputs")
	}
	if changed, err := peer.DecideReview(ctx, key, view.TurnID, choice, nil); err != nil || !changed {
		t.Fatalf("review %s: %v %v", choice, changed, err)
	}
	if choice == conversationturn.ReviewCancel {
		if !slices.Equal(discarded, []string{"B", "C"}) || !writer.matches(key, nil) {
			t.Fatalf("explicit discard: %v", discarded)
		}
		return
	}
	waiters = slices.Clone(waiters)
	waiters[0].Started = true
	waiters[0].Payload = []byte(`{"ID":"B","Claim":"next"}`)
	if err := writer.Save(key, waiters); err != nil {
		t.Fatal(err)
	}
	replayCancel(t, writer, key, "turn", "stop", api.TurnStopped, nil)
	if changed, err := peer.DecideReview(ctx, key, view.TurnID, conversationturn.ReviewCancel, nil); err != nil || changed {
		t.Fatalf("stale discard: %v %v", changed, err)
	}
	if len(discarded) != 0 || !writer.matches(key, waiters) {
		t.Fatal("old control changed active B or waiting C")
	}
}
