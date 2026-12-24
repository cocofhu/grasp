package conversationops

import (
	"encoding/json"
	"errors"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/cocofhu/grasp/internal/databasetest"
	turnqueue "github.com/cocofhu/grasp/plugins/conversation/queue"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/sessionstate"
	"github.com/cocofhu/grasp/plugins/sandbox/records/api/sandboxstate"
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
	for _, id := range []string{"paused", "closed", "unreadable"} {
		payload, err := json.Marshal(Turn{ID: id, Text: "do once", Claim: id})
		if err != nil {
			t.Fatal(err)
		}
		if err := pending.Save(id, []turnqueue.PendingTurn{{ID: id, Payload: payload, Started: true}}); err != nil {
			t.Fatal(err)
		}
		abandonClaim(t, pending, id, id)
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
				return RestoreTarget{Status: sessionstate.Closed}, nil
			default:
				return RestoreTarget{SandboxID: 1, Status: sessionstate.Running}, nil
			}
		},
		SessionIDs: func(uint) []string { return []string{"closed", "paused"} },
		SandboxState: func(uint) (sandboxstate.SandboxStatus, error) {
			if !ready {
				return sandboxstate.SandboxStatusSaving, nil
			}
			return sandboxstate.SandboxStatusRunning, nil
		},
		Settle: func(session, turn, _ string) (bool, error) {
			settlements++
			if session != "paused" || turn != "paused" {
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

func TestDoNotReplayAmbiguousSteering(t *testing.T) {
	start := time.Now()
	rt := Runtime[struct{}]{ports: RuntimePorts[struct{}]{ResumeStart: func(string, string) (time.Time, error) { return start, nil }}}
	turns, err := rt.interruptedTurns("one", []*Turn{
		{ID: "active"},
		{ID: "steer", SteerTargetID: "active"},
		{ID: "next"},
	}, true)
	if err != nil || len(turns) != 2 || !turns[0].ResumeStartedAt.Equal(start) || turns[1].ID != "next" {
		t.Fatalf("restored %+v %v", turns, err)
	}
	// An unstarted waiter is safe to prepare even after a second restart.
	// An unmarked active operation must remain observation-only.
	if turns[0].Preparing || !turns[1].Preparing || !turns[1].RecoverInput {
		t.Fatalf("unexpected preparation markers: active=%+v waiter=%+v", turns[0], turns[1])
	}
	unavailable := errors.New("unknown outcome")
	rt.ports.ResumeStart = func(string, string) (time.Time, error) { return time.Time{}, unavailable }
	if _, err := rt.interruptedTurns("one", []*Turn{{ID: "active"}}, true); !errors.Is(err, unavailable) {
		t.Fatal(err)
	}
}

func TestStaleRecoveryCannotClearNewerAdmissions(t *testing.T) {
	db, err := databasetest.OpenSQLiteTest(filepath.Join(t.TempDir(), "replacement.db"))
	if err != nil {
		t.Fatal(err)
	}
	store := turnqueue.NewPendingStore(db)
	observed := []turnqueue.PendingTurn{{ID: "old", Started: true, Payload: []byte(`{"ID":"old","Claim":"gone"}`)}}
	if err := store.Save("session", observed); err != nil {
		t.Fatal(err)
	}
	abandonClaim(t, store, "session", "gone")
	rt := NewRuntime(&sync.Mutex{}, store, RuntimePorts[struct{}]{
		LoadSession: func(string) (RestoreTarget, error) {
			return RestoreTarget{Status: sessionstate.Running}, nil
		},
		Settle: func(string, string, string) (bool, error) { return true, nil },
	})
	live := []turnqueue.PendingTurn{{ID: "new", Payload: []byte(`{"ID":"new"}`)}}
	if err := turnqueue.NewPendingStore(db).Save("session", live); err != nil {
		t.Fatal(err)
	}
	rt.restoreSession("session", observed)
	sessions, _, err := store.Load()
	if err != nil || len(sessions["session"]) != 1 || sessions["session"][0].ID != "new" {
		t.Fatalf("stale recovery cleared another controller's queue: %+v %v", sessions, err)
	}
}

func abandonClaim(t *testing.T, store *turnqueue.PendingStore, id, claim string) {
	t.Helper()
	if err := store.Relinquish(t.Context(), id, claim); err != nil {
		t.Fatal(err)
	}
}

func isAbandoned(t *testing.T, store *turnqueue.PendingStore, payload []byte) bool {
	t.Helper()
	ok, err := store.Abandoned(payload)
	if err != nil {
		t.Fatal(err)
	}
	return ok
}
