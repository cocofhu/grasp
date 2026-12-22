package conversationops

import (
	"context"
	"encoding/json"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/cocofhu/grasp/internal/gateway/sandboxtest"
	"github.com/cocofhu/grasp/internal/lang"
	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/turnqueue"
)

func TestRecoveryRetriesActivationChangedAfterScan(t *testing.T) {
	store := admissionStore(t)
	const key = "session"
	input := Turn{ID: "turn1", Text: "do once", ClientMessageID: "request", RequestDigest: "digest", Claim: "old", Preparing: true}
	payload, err := json.Marshal(input)
	if err != nil {
		t.Fatal(err)
	}
	prev := turnqueue.PendingTurn{ID: input.ID, Payload: payload, RequestID: input.ClientMessageID, Digest: input.RequestDigest}
	if err := store.Save(key, []turnqueue.PendingTurn{prev}); err != nil {
		t.Fatal(err)
	}
	var calls atomic.Int32
	var first sync.Once
	rt := NewRuntime(&sync.Mutex{}, store, RuntimePorts[admissionQueue]{
		ChatReady:    func() bool { return true },
		QueueOf:      func(q *admissionQueue) *admissionQueue { return q },
		IngestImages: func(context.Context, []models.PromptImage) ([]models.PromptImage, error) { return nil, nil },
		LoadSession: func(id string) (RestoreTarget, error) {
			first.Do(func() {
				// Previous controller activates the queued item between scan and takeover, then stops before preparing it.
				a := store.Fenced()
				a.Expect([]turnqueue.PendingTurn{prev})
				next := prev
				next.Started = true
				abandonClaim(t, store, input.Claim)
				if err := a.Save(key, []turnqueue.PendingTurn{next}); err != nil {
					t.Fatal(err)
				}
			})
			return RestoreTarget{Status: models.ConversationStatusRunning}, nil
		},
		NewChat: func(id string) *admissionQueue {
			q, _ := NewQueue(key, lang.EN, store, QueueHooks{
				Execute: func(_ context.Context, q *Turn) (bool, error) {
					if q.ID == input.ID {
						calls.Add(1)
					}
					return false, nil
				},
				Publish: func(string, map[string]any) {},
			})
			return q
		},
	})
	rt.RestoreQueuedTurns()
	if !rt.Deferred(key) || calls.Load() != 0 {
		t.Fatal("changed FIFO was published before the new claim was durable")
	}
	for range 2 {
		rt.RestoreQueuedTurns()
		if q := rt.Lookup(key); q != nil {
			sandboxtest.WaitFor(t, "idle", q.Idle)
		}
	}
	rr, known, err := rt.LookupReceipt(t.Context(), key, "request", "digest")
	if err != nil {
		t.Fatal(err)
	}
	rows, _, err := store.Load()
	if err != nil {
		t.Fatal(err)
	}
	_, e := rt.Enqueue(key, &Turn{ClientMessageID: "new", Text: "followup"})
	if q := rt.Lookup(key); q != nil {
		sandboxtest.WaitFor(t, "idle after followup", q.Idle)
	}
	t.Logf("deferred=%v active=%d executions=%d receipt=%s known=%v pending=%d enqueueErr=%v", rt.Deferred(key), rt.ActiveCount(), calls.Load(), rr, known, len(rows[key]), e)
	if rr != input.ID || !known || rt.Deferred(key) || calls.Load() != 1 || len(rows[key]) != 0 || e != nil {
		t.Fatal("lost recovery")
	}
}

func TestWaitingDiscoveryLeavesPeerActivationAlone(t *testing.T) {
	store := admissionStore(t)
	const key = "peer"
	release, err := store.Claims().HoldClaim("owner")
	if err != nil {
		t.Fatal(err)
	}
	defer release(true)
	head := turnqueue.PendingTurn{ID: "first", Payload: []byte(`{"ID":"first","Text":"original","Claim":"owner"}`)}
	waiter := turnqueue.PendingTurn{ID: "second", Payload: []byte(`{"ID":"second","Text":"pending"}`)}
	var attempts int
	rt := NewRuntime(&sync.Mutex{}, store, RuntimePorts[admissionQueue]{
		ChatReady:    func() bool { return true },
		QueueOf:      func(q *admissionQueue) *admissionQueue { return q },
		IngestImages: func(context.Context, []models.PromptImage) ([]models.PromptImage, error) { return nil, nil },
		LoadSession: func(id string) (RestoreTarget, error) {
			// A peer activates the newly discovered queue after the recovery
			// snapshot, but before this process can claim it.
			attempts++
			head.Started = true
			if err := store.Save(id, []turnqueue.PendingTurn{head, waiter}); err != nil {
				t.Fatal(err)
			}
			return RestoreTarget{Status: models.ConversationStatusRunning}, nil
		},
		NewChat: func(id string) *admissionQueue {
			q, _ := NewQueue(id, lang.EN, store, QueueHooks{
				Execute: func(_ context.Context, q *Turn) (bool, error) {
					if q.Text != "followup" {
						t.Errorf("replayed peer turn %q", q.Text)
					}
					return false, nil
				},
				Publish: func(string, map[string]any) {},
			})
			return q
		},
	})
	if err := store.Save(key, []turnqueue.PendingTurn{head}); err != nil {
		t.Fatal(err)
	}
	for range 3 {
		rt.RestoreQueuedTurns()
	}
	rows, _, err := store.Load()
	if err != nil || attempts != 1 || rt.Deferred(key) || len(rows[key]) != 2 || !rows[key][0].Started {
		t.Fatalf("attempts=%d deferred=%v peer=%v err=%v", attempts, rt.Deferred(key), rows[key], err)
	}
	if err := store.Save(key, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := rt.Enqueue(key, &Turn{Text: "followup"}); err != nil {
		t.Fatal(err)
	}
	sandboxtest.WaitFor(t, "followup", rt.Lookup(key).Idle)
}
