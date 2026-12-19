package soloflow

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/cocofhu/grasp/internal/apperr"
	"github.com/cocofhu/grasp/internal/chatsession"
	"github.com/cocofhu/grasp/internal/databasetest"
	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/sandboxgw"
)

func TestAmbiguousDeliveryUntilResidentRecovery(t *testing.T) {
	db, err := databasetest.OpenSQLiteTest(filepath.Join(t.TempDir(), "resume.db"))
	if err != nil {
		t.Fatal(err)
	}
	pending := chatsession.NewPendingStore(db)
	payload, err := json.Marshal(Turn{ID: "delivered", Text: "do once"})
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"paused", "closed", "unreadable"} {
		if err := pending.Save(PendingSurface, id, []chatsession.PendingTurn{{ID: id + "-row", Payload: payload, Started: true}}); err != nil {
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
				return RestoreTarget{Status: models.SoloStatusClosed}, nil
			default:
				return RestoreTarget{SandboxID: 1, Status: models.SoloStatusRunning}, nil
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
	if settlements != 1 || rt.SoloRecoveryPending("paused") || rt.Lookup("paused") != nil {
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
	turns, err := rt.interruptedTurns("one", []chatsession.PendingTurn{
		{Payload: []byte("broken")},
		{Payload: []byte(`{"ID":"steer","SteerTargetID":"active"}`)},
		{Payload: []byte(`{"ID":"active"}`), Started: true},
		{Payload: []byte(`{"ID":"next"}`)},
	})
	if err != nil || len(turns) != 2 || !turns[0].ResumeStartedAt.Equal(start) || turns[1].ID != "next" {
		t.Fatalf("restored %+v %v", turns, err)
	}
	unavailable := errors.New("unknown outcome")
	rt.ports.ResumeStart = func(string, string) (time.Time, error) { return time.Time{}, unavailable }
	if _, err := rt.interruptedTurns("one", []chatsession.PendingTurn{{Payload: []byte(`{"ID":"active"}`), Started: true}}); !errors.Is(err, unavailable) {
		t.Fatal(err)
	}
}

func TestWakeReportsPendingSnapshotAndKeepsTypedFailure(t *testing.T) {
	target := SessionTarget{Status: models.SoloStatusRunning, SandboxID: 9}
	if WakeSession(t.Context(), SessionTarget{}, nil, nil) == nil || WakeSession(t.Context(), target, nil, nil) == nil {
		t.Fatal("unavailable accepted")
	}
	for _, failure := range []error{nil, sandboxgw.ErrPausePending, sessionNotRunning(), errors.New("disconnected")} {
		err := WakeSession(t.Context(), target, func(_ context.Context, id uint) error {
			if id != 9 {
				t.Errorf("wrong sandbox: %d", id)
			}
			return failure
		}, func(error) string { return "offline" })
		if !errors.Is(err, failure) {
			t.Fatalf("lost cause: %v", err)
		}
		var typed *apperr.Error
		if errors.Is(failure, sandboxgw.ErrPausePending) && (!errors.As(err, &typed) || typed.Code != apperr.PausePending) {
			t.Fatalf("expected retryable snapshot: %v", err)
		}
	}
}

func TestStaleRecoveryCannotClearNewerAdmissions(t *testing.T) {
	db, err := databasetest.OpenSQLiteTest(filepath.Join(t.TempDir(), "replacement.db"))
	if err != nil {
		t.Fatal(err)
	}
	store := chatsession.NewPendingStore(db)
	observed := []chatsession.PendingTurn{{ID: "old", Started: true, Payload: []byte(`{"ID":"old"}`)}}
	if err := store.Save(PendingSurface, "session", observed); err != nil {
		t.Fatal(err)
	}
	rt := NewRuntime(&sync.Mutex{}, store, RuntimePorts[struct{}]{
		LoadSession: func(string) (RestoreTarget, error) {
			return RestoreTarget{Status: models.SoloStatusRunning}, nil
		},
		Settle: func(string, string, string) (bool, error) { return true, nil },
	})
	live := []chatsession.PendingTurn{{ID: "new", Payload: []byte(`{"ID":"new"}`)}}
	if err := store.Save(PendingSurface, "session", live); err != nil {
		t.Fatal(err)
	}
	rt.restoreSession("session", observed)
	sessions, _, err := store.Load(PendingSurface)
	if err != nil || len(sessions["session"]) != 1 || sessions["session"][0].ID != "new" {
		t.Fatalf("stale recovery cleared another controller's queue: %+v %v", sessions, err)
	}
}
