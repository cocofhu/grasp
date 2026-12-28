package conversationops

import (
	"bytes"
	"context"
	"sync"
	"testing"

	"github.com/cocofhu/grasp/internal/databasetest"
	turnqueue "github.com/cocofhu/grasp/plugins/conversation/queue"
	turnqueueschema "github.com/cocofhu/grasp/plugins/conversation/queue/schema"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/sessionstate"
	"github.com/cocofhu/grasp/plugins/sandbox/gateway/sandboxtest"
)

// Neither a healthy head nor a healthy tail may be processed in isolation.
// Check both startup and rescan, then repair the entry without re-admission.
func TestCorruptSnapshotDefersBeforeSettlement(t *testing.T) {
	for name, bad := range map[string]turnqueue.PendingTurn{
		"malformed":         {ID: "B", Payload: []byte(`{"ID":"B"`)},
		"empty":             {ID: "B", Payload: []byte(`{"ID":""}`)},
		"mismatch":          {ID: "B", Payload: []byte(`{"ID":"another"}`)},
		"unmarked dispatch": {ID: "B", Payload: []byte(`{"ID":"B","ResumeStartedAt":"2026-01-01T00:00:00Z"}`)},
		"second activation": {ID: "B", Payload: []byte(`{"ID":"B"}`), Started: true},
	} {
		t.Run(name, func(t *testing.T) { verifyCorruptSnapshot(t, bad) })
	}
}
func verifyCorruptSnapshot(t *testing.T, bad turnqueue.PendingTurn) {
	t.Helper()
	db := databasetest.TemporarySQLite(t)
	store := turnqueue.NewPendingStore(db)
	head := turnqueue.PendingTurn{ID: "A", Payload: []byte(`{"ID":"A","Claim":"gone"}`), Started: true}
	bad.RequestID, bad.Digest = "request", "digest"
	if err := store.Save("session", []turnqueue.PendingTurn{head, bad}); err != nil {
		t.Fatal(err)
	}
	abandonClaim(t, store, "session", "gone")
	var settlements int
	executed := make(chan string, 2)
	rt := NewRuntime(&sync.Mutex{}, store, RuntimePorts[admissionQueue]{
		ChatReady: func() bool { return true },
		QueueOf:   func(q *admissionQueue) *admissionQueue { return q },
		NewChat: func(id string) *admissionQueue {
			q, _ := NewQueue(id, store, QueueHooks{
				Execute: func(_ context.Context, q *Turn) (bool, error) { executed <- q.ID; return false, nil },
				Publish: func(string, map[string]any) {},
			})
			return q
		},
		LoadSession: func(string) (RestoreTarget, error) {
			return RestoreTarget{Status: sessionstate.Running}, nil
		},
		Settle: func(string, string, string) (bool, error) { settlements++; return true, nil },
	})
	for range 2 {
		rt.RestoreQueuedTurns()
	}
	if err := rt.ClearDeferred("session"); err == nil {
		t.Fatal("sandbox removal cleared a damaged queue")
	}
	rows, err := store.ReadQueue(t.Context(), "session", true)
	if err != nil || len(rows) != 2 || !bytes.Equal(rows[1].Payload, bad.Payload) || !rt.Deferred("session") || settlements != 0 {
		t.Fatalf("damaged queue changed: rows=%v settlements=%d err=%v", rows, settlements, err)
	}
	if id, known, err := rt.LookupReceipt(t.Context(), "session", "request", "digest"); err != nil || !known || id != "B" {
		t.Fatalf("lost receipt for damaged input: %q %v %v", id, known, err)
	}
	bad.Started = false
	bad.Payload = []byte(`{"ID":"B","Text":"repaired"}`)
	if err := db.Model(&turnqueueschema.ChatPendingTurn{}).Where("id = ?", "B").Updates(map[string]any{"started": false}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Model(&turnqueueschema.ChatPendingTurn{ID: "B"}).Select("Payload").Updates(&turnqueueschema.ChatPendingTurn{Payload: bad.Payload}).Error; err != nil {
		t.Fatal(err)
	}
	rt.RestoreQueuedTurns()
	if rt.Lookup("session") == nil {
		t.Fatal("no worker after repair")
	}
	sandboxtest.WaitFor(t, "drain repaired queue", rt.Lookup("session").Idle)
	if rt.Deferred("session") || settlements != 1 || len(executed) != 1 || <-executed != "B" {
		t.Fatalf("repair did not recover queue: %d settlements", settlements)
	}

}

func TestActivationWithMissingClaimCannotBeTakenOver(t *testing.T) {
	db := databasetest.TemporarySQLite(t)
	store := turnqueue.NewPendingStore(db)
	for session, payload := range map[string]string{"no-claim": `{"ID":"no-claim"}`, "missing-lease": `{"ID":"missing-lease","Claim":"lost"}`} {
		if err := store.Save(session, []turnqueue.PendingTurn{{ID: session, Payload: []byte(payload), Started: true}}); err != nil {
			t.Fatal(err)
		}
	}
	if err := db.Where("claim = ?", "lost").Delete(&turnqueueschema.ChatExecution{}).Error; err != nil {
		t.Fatal(err)
	}
	rt := blockedAdmissionRuntime(store, "", func() { t.Fatal("unowned activation reached reconciliation") })
	for range 2 {
		rt.RestoreQueuedTurns()
	}
	for _, id := range []string{"no-claim", "missing-lease"} {
		if ok, err := store.HasPending(id); err != nil || !ok || !rt.Deferred(id) {
			t.Fatalf("did not preserve %s: %v", id, err)
		}
	}
}

// Pause after one has retired and before the pump starts two. An inline
// input admitted here has no delivery target. A later standalone request
// may still offer the waiting item to two without changing its receipt.
func TestInlineSteerBetweenActivations(t *testing.T) {
	store := admissionStore(t)
	defer store.StopEdits()
	transition, advance := make(chan struct{}), make(chan struct{})
	finishFirst, finishSecond := make(chan struct{}), make(chan struct{})
	resume := sync.OnceFunc(func() { close(advance) })
	defer resume()
	finish := sync.OnceFunc(func() { close(finishSecond) })
	defer finish()
	release := sync.OnceFunc(func() { close(finishFirst) })
	defer release()
	pause := sync.OnceFunc(func() { close(transition); <-advance })
	var deliveries int
	q, _ := NewQueue("session", store, QueueHooks{
		Publish: func(event string, _ map[string]any) {
			if event == turnqueue.EventTurnDone {
				pause()
			}
		},
		Execute: func(_ context.Context, turn *Turn) (bool, error) {
			switch turn.ID {
			case "one":
				<-finishFirst
			case "two":
				<-finishSecond
			default:
				t.Errorf("joined input executed again: %s", turn.ID)
			}
			return false, nil
		},
		SteerTarget: func() (uint, bool) { return 1, true },
		Steer: func(_ context.Context, _ uint, target string, item *Turn, claim func() bool) turnqueue.SteerResult {
			deliveries++
			if target != "two" || item.ID != "three" || !claim() {
				t.Error("unexpected delivery")
			}
			return turnqueue.SteerJoined
		},
	})
	enqueue := func(turn *Turn) {
		t.Helper()
		if _, err := q.Enqueue(turn, turn.checkAdmissionOrder); err != nil {
			t.Fatal(err)
		}
	}
	enqueue(&Turn{ID: "one", Claim: "first"})
	enqueue(&Turn{ID: "two", Claim: "second"})
	release()
	sandboxtest.WaitFor(t, "between turns", func() bool {
		select {
		case <-transition:
			return true
		default:
			return false
		}
	})
	item := &Turn{ID: "three", Claim: "third", ClientMessageID: "request", RequestDigest: "digest", InlineSteer: true}
	enqueue(item)
	resume()
	sandboxtest.WaitFor(t, "second turn active", func() bool { active, ok := q.Active(); return ok && active.ID == "two" })
	actions := QueueActions{
		RequireOwner: func(string, string) error { return nil },
		Lookup:       func(string) *admissionQueue { return q },
		Pending:      store,
	}
	ctx := t.Context()
	got, err := actions.Steer(ctx, "session", "owner", item.ID, &turnqueue.SteerAdmission{Claim: item.AdmissionClaim, RequestID: item.ClientMessageID})
	got, err = store.SettleSteer(ctx, "session", item.ClientMessageID, item.ID, got, err)
	if err != nil || got != turnqueue.SteerOutcomeQueued || deliveries != 0 || q.CancelRequested() {
		t.Fatalf("inline steer: got=%q err=%v deliveries=%d", got, err, deliveries)
	}
	got, err = actions.Steer(ctx, "session", "owner", item.ID, nil)
	if err != nil || got != turnqueue.SteerOutcomeJoined || deliveries != 1 {
		t.Fatalf("standalone steer: got=%q err=%v deliveries=%d", got, err, deliveries)
	}
	finish()
	sandboxtest.WaitFor(t, "worker drained", q.Idle)
	if rows, err := store.ReadQueue(ctx, "session", false); err != nil || len(rows) != 0 {
		t.Fatalf("joined input still persisted: %+v %v", rows, err)
	}
	if saved, err := store.WaitSteerReceipt(ctx, "session", item.ClientMessageID, item.ID); err != nil || saved != turnqueue.SteerOutcomeQueued {
		t.Fatalf("standalone action replaced the inline receipt: %q %v", saved, err)
	}
}

func TestHandoffTargetsEmbeddedSteer(t *testing.T) {
	store := admissionStore(t)
	defer store.StopEdits()
	done := make(chan struct{})
	finish := sync.OnceFunc(func() { close(done) })
	defer finish()
	executed := make(chan string, 2)
	queue, _ := NewQueue("session", store, QueueHooks{
		Publish: func(string, map[string]any) {},
		Execute: func(_ context.Context, turn *Turn) (bool, error) {
			executed <- turn.ID
			<-done
			return false, nil
		},
		SteerTarget: func() (uint, bool) { return 1, true },
		Steer: func(context.Context, uint, string, *Turn, func() bool) turnqueue.SteerResult {
			t.Error("embedded prompt reached a worker with project discovery")
			return turnqueue.SteerJoined
		},
	})
	owner := &Turn{ID: "owner", Claim: "one", HandoffDiscovery: true}
	if _, err := queue.Enqueue(owner, nil); err != nil {
		t.Fatal(err)
	}
	sandboxtest.WaitFor(t, "owner executing", func() bool { return len(executed) == 1 })
	drawer := &Turn{ID: "drawer", Claim: "two", Embedded: true}
	if _, err := queue.Enqueue(drawer, nil); err != nil {
		t.Fatal(err)
	}
	if got, err := queue.Steer(t.Context(), drawer.ID, nil); err != nil || got != turnqueue.SteerOutcomeNext || queue.CancelRequested() {
		t.Fatalf("expected a separate embedded turn: %s %v", got, err)
	}
	finish()
	sandboxtest.WaitFor(t, "separate turns completed", queue.Idle)
	if len(executed) != 2 || <-executed != owner.ID || <-executed != drawer.ID {
		t.Error("unexpected delivery order")
	}
}
