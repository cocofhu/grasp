package conversationops

import (
	"encoding/json"
	"testing"

	"github.com/cocofhu/grasp/internal/lang"
	turnqueue "github.com/cocofhu/grasp/plugins/conversation/queue"
)

func TestPeerSubscriptionsShareOneReadOnlyWatch(t *testing.T) {
	const key = "queued"
	store := admissionStore(t)
	turn := Turn{ID: "pending", Text: "waiting", Claim: "private", RequestDigest: "internal"}
	raw, err := json.Marshal(turn)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Save(key, []turnqueue.PendingTurn{{ID: turn.ID, Payload: raw}}); err != nil {
		t.Fatal(err)
	}
	queue, stream := NewQueue(key, lang.EN, store, QueueHooks{})
	o := NewQueueObserver(store, key, queue, stream)
	subscribe := func() func() {
		t.Helper()
		ch, stop, err := o.Subscribe(-1, nil, func(map[string]any, bool) {}, func(map[string]any) {})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(stop)
		head := <-ch
		items, _ := head.Payload["items"].([]map[string]any)
		if head.Payload["busy"] != false || len(items) != 1 || items[0]["id"] != turn.ID ||
			items[0]["claim"] != nil || items[0]["requestDigest"] != nil || !queue.Idle() {
			t.Fatalf("unexpected waiting snapshot: %v", head.Payload)
		}
		return stop
	}
	watch := func() *queueWatch {
		o.mu.Lock()
		defer o.mu.Unlock()
		return o.watch
	}
	first := subscribe()
	w := watch()
	second := subscribe()
	first()
	first()
	if w == nil || watch() != w {
		t.Fatal("closing one viewer interrupted the shared observer")
	}
	second()
	if watch() != nil {
		t.Fatal("observer outlived the last viewer")
	}
	if err := store.Save(key, []turnqueue.PendingTurn{{ID: "different", Payload: raw}}); err != nil {
		t.Fatal(err)
	}
	if _, _, err := o.Subscribe(-1, nil, nil, nil); err == nil {
		t.Fatal("inconsistent stored IDs were reported as a valid snapshot")
	}
}
