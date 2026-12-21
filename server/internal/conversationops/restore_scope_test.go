package conversationops

import (
	"encoding/json"
	"errors"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/cocofhu/grasp/internal/databasetest"
	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/turnqueue"
)

func TestCancelledPreparationCannotBecomeSteeringInput(t *testing.T) {
	stopped := &Turn{ID: "stopped", Text: "cancelled", Preparing: true, CancelOnResume: true}
	next := &Turn{ID: "next", Text: "next", Preparing: true}
	if err := validateTurnOrder([]*Turn{stopped, next}); err != nil {
		t.Fatal(err)
	}
	if validateTurnOrder([]*Turn{next, stopped}) == nil || stopped.joinsRunningTurn() || !next.joinsRunningTurn() {
		t.Fatal("a cancelled input must be settled before later turns can start")
	}
}

func TestAmbiguousDeliveryUntilResidentRecovery(t *testing.T) {
	db, err := databasetest.OpenSQLiteTest(filepath.Join(t.TempDir(), "resume.db"))
	if err != nil {
		t.Fatal(err)
	}
	pending := turnqueue.NewPendingStore(db)
	payload, err := json.Marshal(Turn{ID: "delivered", Text: "do once"})
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"paused", "closed", "unreadable"} {
		if err := pending.Save(id, []turnqueue.PendingTurn{{ID: id + "-row", Payload: payload, Started: true}}); err != nil {
			t.Fatal(err)
		}
	}
	ready := false
	var settlements int
	rt := NewRuntime(&sync.Mutex{}, pending, RuntimePorts[struct{}]{
		ChatReady: func() bool { return true },
		LoadSession: func(id string) (RestoreTarget, error) {
			switch id {
			case "unreadable":
				return RestoreTarget{}, errors.New("unavailable")
			case "closed":
				return RestoreTarget{Status: models.ConversationStatusClosed}, nil
			default:
				return RestoreTarget{SandboxID: 1, Status: models.ConversationStatusRunning}, nil
			}
		},
		SessionIDs: func(uint) []string { return []string{"closed", "paused"} },
		SandboxState: func(uint) (models.SandboxStatus, error) {
			if !ready {
				return models.SandboxStatusSaving, nil
			}
			return models.SandboxStatusRunning, nil
		},
		Settle: func(session, turn, _ string) (bool, error) {
			settlements++
			if session != "paused" || turn != "delivered" {
				t.Errorf("wrong settlement %s/%s", session, turn)
			}
			return true, nil
		},
	})
	rt.RetryDeferredRestores(1)
	rt.RestoreQueuedTurns()
	if !rt.Deferred("paused") || !rt.Deferred("unreadable") || rt.Deferred("closed") || settlements != 0 {
		t.Fatal("unexpected deferred state")
	}
	if _, known, err := rt.LookupReceipt(t.Context(), "paused", "missing", ""); known || err != nil {
		t.Fatalf("ambiguous request known: %v", err)
	}
	if _, err := rt.Enqueue("paused", &Turn{Text: "retry"}); err == nil {
		t.Fatal("accepted while recovering")
	}
	ready = true
	rt.RetryDeferredRestores(1)
	rt.RetryDeferredRestores(1)
	if settlements != 1 || rt.ConversationRecoveryPending("paused") || rt.Lookup("paused") != nil {
		t.Fatal("completed turn replayed")
	}
	if _, known, err := rt.LookupReceipt(t.Context(), "paused", "missing", ""); !known || err != nil {
		t.Fatalf("unknown after recovery: %v", err)
	}
	if err := rt.ClearDeferred("unreadable"); err != nil {
		t.Fatal(err)
	}
	rt.RestoreQueuedTurns()
}

func TestDoNotReplayAmbiguousSteeringOrCorruptTurns(t *testing.T) {
	start := time.Now()
	rt := Runtime[struct{}]{ports: RuntimePorts[struct{}]{ResumeStart: func(string, string) (time.Time, error) { return start, nil }}}
	turns, err := rt.interruptedTurns("one", []turnqueue.PendingTurn{
		{Payload: []byte("broken")},
		{Payload: []byte(`{"ID":"steer","SteerTargetID":"active"}`)},
		{Payload: []byte(`{"ID":"active"}`), Started: true},
		{Payload: []byte(`{"ID":"next"}`)},
	})
	if err != nil || len(turns) != 2 || !turns[0].ResumeStartedAt.Equal(start) || turns[1].ID != "next" {
		t.Fatalf("restored %+v %v", turns, err)
	}
	// A legacy waiter is safe to prepare even after a second restart.
	// An unmarked active operation must remain observation-only.
	if turns[0].Preparing || !turns[1].Preparing || !turns[1].RecoverInput {
		t.Fatalf("unexpected preparation markers: active=%+v waiter=%+v", turns[0], turns[1])
	}
	unavailable := errors.New("unknown outcome")
	rt.ports.ResumeStart = func(string, string) (time.Time, error) { return time.Time{}, unavailable }
	if _, err := rt.interruptedTurns("one", []turnqueue.PendingTurn{{Payload: []byte(`{"ID":"active"}`), Started: true}}); !errors.Is(err, unavailable) {
		t.Fatal(err)
	}
}

func TestStaleRecoveryCannotClearNewerAdmissions(t *testing.T) {
	db, err := databasetest.OpenSQLiteTest(filepath.Join(t.TempDir(), "replacement.db"))
	if err != nil {
		t.Fatal(err)
	}
	store := turnqueue.NewPendingStore(db)
	observed := []turnqueue.PendingTurn{{ID: "old", Started: true, Payload: []byte(`{"ID":"old"}`)}}
	if err := store.Save("session", observed); err != nil {
		t.Fatal(err)
	}
	rt := NewRuntime(&sync.Mutex{}, store, RuntimePorts[struct{}]{
		LoadSession: func(string) (RestoreTarget, error) {
			return RestoreTarget{Status: models.ConversationStatusRunning}, nil
		},
		Settle: func(string, string, string) (bool, error) { return true, nil },
	})
	live := []turnqueue.PendingTurn{{ID: "new", Payload: []byte(`{"ID":"new"}`)}}
	if err := store.Save("session", live); err != nil {
		t.Fatal(err)
	}
	rt.restoreSession("session", observed)
	sessions, _, err := store.Load()
	if err != nil || len(sessions["session"]) != 1 || sessions["session"][0].ID != "new" {
		t.Fatalf("stale recovery cleared another controller's queue: %+v %v", sessions, err)
	}
}
