package conversationops

import (
	"bytes"
	"context"
	"sync"
	"testing"

	"github.com/cocofhu/grasp/internal/gateway/sandboxtest"
	"github.com/cocofhu/grasp/internal/lang"
	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/turnqueue"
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
		t.Run(name, func(t *testing.T) {
			store := admissionStore(t)
			abandonClaim(t, store, "gone")
			head := turnqueue.PendingTurn{ID: "A", Payload: []byte(`{"ID":"A","Claim":"gone"}`), Started: true}
			bad.RequestID, bad.Digest = "request", "digest"
			if err := store.Save("session", []turnqueue.PendingTurn{head, bad}); err != nil {
				t.Fatal(err)
			}
			var settlements int
			executed := make(chan string, 2)
			rt := NewRuntime(&sync.Mutex{}, store, RuntimePorts[admissionQueue]{
				ChatReady: func() bool { return true },
				QueueOf:   func(q *admissionQueue) *admissionQueue { return q },
				NewChat: func(id string) *admissionQueue {
					q, _ := NewQueue(id, lang.EN, store, QueueHooks{
						Execute: func(_ context.Context, q *Turn) (bool, error) { executed <- q.ID; return false, nil },
						Publish: func(string, map[string]any) {},
					})
					return q
				},
				LoadSession: func(string) (RestoreTarget, error) {
					return RestoreTarget{Status: models.ConversationStatusRunning}, nil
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
			if err := store.Save("session", []turnqueue.PendingTurn{head, bad}); err != nil {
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
		})
	}
}

func TestActivationWithMissingClaimCannotBeTakenOver(t *testing.T) {
	store := admissionStore(t)
	for session, payload := range map[string]string{"no-claim": `{"ID":"no-claim"}`, "missing-marker": `{"ID":"missing-marker","Claim":"lost"}`} {
		if err := store.Save(session, []turnqueue.PendingTurn{{ID: session, Payload: []byte(payload), Started: true}}); err != nil {
			t.Fatal(err)
		}
	}
	rt := blockedAdmissionRuntime(store, "", func() { t.Fatal("unowned activation reached reconciliation") })
	for range 2 {
		rt.RestoreQueuedTurns()
	}
	for _, id := range []string{"no-claim", "missing-marker"} {
		if ok, err := store.HasPending(id); err != nil || !ok || !rt.Deferred(id) {
			t.Fatalf("did not preserve %s: %v", id, err)
		}
	}
}
