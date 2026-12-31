package conversationops

import (
	"context"
	"encoding/json"
	"sync/atomic"
	"testing"
	"time"

	"gorm.io/gorm"

	"github.com/cocofhu/grasp/internal/databasetest"
	turnqueue "github.com/cocofhu/grasp/plugins/conversation/queue"
	conversationapi "github.com/cocofhu/grasp/plugins/conversation/records/api"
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
	queue, stream := NewQueue(key, store, QueueHooks{})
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

func TestSubscribeDuringPeerActivation(t *testing.T) { checkActivation(t, false) }
func TestSubscribeDuringPeerSwitch(t *testing.T)     { checkActivation(t, true) }

func checkActivation(t *testing.T, switching bool) {
	const key = "chat"
	db := databasetest.TemporarySQLite(t)
	store := turnqueue.NewPendingStore(db)
	writer := store.Fenced()
	source := turnqueue.NewStream(32)
	source.Bind(writer, key)
	q, stream := NewQueue(key, store, QueueHooks{})
	o := NewQueueObserver(store, key, q, stream)
	read, proceed := make(chan struct{}), make(chan struct{})
	var paused atomic.Bool
	register := db.Callback().Query().After("gorm:query").Register
	if switching {
		register = db.Callback().Query().Before("gorm:query").Register
		old, _ := json.Marshal(Turn{ID: "old", Claim: "old", Text: "stale"})
		if err := writer.Save(key, []turnqueue.PendingTurn{{ID: "old", Started: true, Payload: old}}); err != nil {
			t.Fatal(err)
		}
		source.Session(turnqueue.EventTurnBegin, nil, turnqueue.KeepBegin)
		source.Acp(json.RawMessage(`{"delta":"stale"}`))
	}
	if err := register("pause_idle_read", func(tx *gorm.DB) {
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
	start := 0
	if switching {
		if err := writer.Save(key, nil); err != nil {
			close(proceed)
			t.Fatal(err)
		}
		source.Session("done", nil, turnqueue.KeepEnd)
		start = 3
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
	head := <-sub.events
	if switching {
		item, _ := head.Payload["activeItem"].(map[string]any)
		if item["id"] != "turn" {
			t.Fatalf("wrong queue snapshot %v", head.Payload)
		}
	}
	source.Acp(json.RawMessage(`{"delta":"b"}`))
	for want := start; want < start+3; {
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

func TestLiveHistoryAndSettingNotifications(t *testing.T) {
	store := admissionStore(t)
	queue, stream := NewQueue("chat", store, QueueHooks{})
	observer := NewQueueObserver(store, "chat", queue, stream)
	watch := &queueWatch{version: &conversationapi.Session{}}
	frames, stop := stream.Subscribe(func() (map[string]any, bool) { return nil, false }, -1)
	defer stop()
	<-frames
	for _, tc := range []struct {
		change            conversationapi.Session
		history, settings bool
	}{
		{conversationapi.Session{HistoryRevision: 1, CurrentModelID: "aux"}, true, true},
		{conversationapi.Session{HistoryRevision: 1, CurrentModelID: "aux", CurrentReasoningEffort: "high"}, false, true},
		{conversationapi.Session{HistoryRevision: 2, CurrentModelID: "aux", CurrentReasoningEffort: "high"}, true, false},
		{conversationapi.Session{HistoryRevision: 2, CurrentModelID: "aux", CurrentReasoningEffort: "high", Title: "Review"}, false, true},
	} {
		observer.ReadVersion = func(context.Context, string) (*conversationapi.Session, error) { return &tc.change, nil }
		observer.notifyLiveChanges(t.Context(), watch)
		observer.notifyLiveChanges(t.Context(), watch)
		if len(frames) != 1 {
			t.Fatalf("got %d notifications for %+v", len(frames), tc.change)
		}
		ev := <-frames
		if (ev.Payload["historyChanged"] == true) != tc.history || (ev.Payload["sessionChanged"] == true) != tc.settings {
			t.Fatalf("lost refresh signal: %v", ev.Payload)
		}
	}
}

type artifactWakeups struct {
	hints   chan struct{}
	stopped chan struct{}
}

func (h artifactWakeups) Watch(key string) (<-chan struct{}, func()) {
	if key != ArtifactWakeKey("chat") {
		return nil, func() {}
	}
	return h.hints, func() { close(h.stopped) }
}

func (h artifactWakeups) NotifyPeers(key string) { h.Notify(key) }

func (h artifactWakeups) Notify(key string) {
	if key == ArtifactWakeKey("chat") {
		h.hints <- struct{}{}
	}
}

func TestPeerArtifactInvalidation(t *testing.T) {
	bus := artifactWakeups{make(chan struct{}, 1), make(chan struct{})}
	store := admissionStore(t).WithWakeups(bus)
	queue, stream := NewQueue("chat", store, QueueHooks{})
	observer := NewQueueObserver(store, "chat", queue, stream)
	events, stop, err := observer.Subscribe(-1, nil, func(map[string]any, bool) {}, func(map[string]any) {})
	if err != nil {
		t.Fatal(err)
	}
	defer stop()
	<-events
	store.NotifyPeers(ArtifactWakeKey("chat"))
	select {
	case e := <-events:
		if e.Event != turnqueue.EventArtifact || len(e.Payload) != 1 || e.Payload["action"] != "changed" {
			t.Fatalf("unexpected resource hint: %v", e)
		}
	case <-time.After(time.Second):
		t.Fatal("peer invalidation not received")
	}
	stop()
	select {
	case <-bus.stopped:
	case <-time.After(time.Second):
		t.Fatal("peer watch outlived subscription")
	}
}
