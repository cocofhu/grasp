package conversationops

import (
	"encoding/json"
	"sync/atomic"
	"testing"
	"time"

	"gorm.io/gorm"

	"github.com/cocofhu/grasp/internal/databasetest"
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

func TestSubscribeDuringPeerActivation(t *testing.T) {
	const key = "chat"
	db := databasetest.TemporarySQLite(t)
	store := turnqueue.NewPendingStore(db)
	writer := store.Fenced()
	source := turnqueue.NewStream(32)
	source.Bind(writer, key)
	q, stream := NewQueue(key, lang.EN, store, QueueHooks{})
	o := NewQueueObserver(store, key, q, stream)
	read, proceed := make(chan struct{}), make(chan struct{})
	var paused atomic.Bool
	if err := db.Callback().Query().After("gorm:query").Register("pause_idle_read", func(tx *gorm.DB) {
		if tx.Statement.Table == "chat_pending_turns" && paused.CompareAndSwap(false, true) {
			close(read)
			<-proceed
		}
	}); err != nil {
		t.Fatal(err)
	}
	type subscription struct {
		events <-chan turnqueue.Event
		stop   func()
		err    error
	}
	result := make(chan subscription, 1)
	go func() {
		events, stop, err := o.Subscribe(-1, nil, func(map[string]any, bool) {}, func(map[string]any) {})
		result <- subscription{events, stop, err}
	}()
	select {
	case <-read:
	case <-time.After(3 * time.Second):
		close(proceed)
		t.Fatal("idle snapshot not read")
	}
	payload, err := json.Marshal(Turn{ID: "turn", Claim: "owner", Text: "hi"})
	if err != nil {
		t.Fatal(err)
	}
	if err := writer.Save(key, []turnqueue.PendingTurn{{ID: "turn", Started: true, Payload: payload}}); err != nil {
		close(proceed)
		t.Fatal(err)
	}
	source.Session(turnqueue.EventTurnBegin, nil, turnqueue.KeepBegin)
	source.Acp(json.RawMessage(`{"delta":"a"}`))
	close(proceed)
	sub := <-result
	if sub.err != nil {
		t.Fatal(sub.err)
	}
	defer sub.stop()
	<-sub.events
	source.Acp(json.RawMessage(`{"delta":"b"}`))
	for want := 0; want < 3; {
		select {
		case ev := <-sub.events:
			if ev.Seq < 0 {
				continue
			}
			if ev.Seq != want {
				t.Fatalf("first live frame %d, want %d", ev.Seq, want)
			}
			want++
		case <-time.After(4 * time.Second):
			t.Fatalf("missing frame %d", want)
		}
	}
}
