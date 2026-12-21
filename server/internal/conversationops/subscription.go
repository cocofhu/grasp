package conversationops

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"sync"
	"time"

	"github.com/cocofhu/grasp/internal/turnqueue"
)

// QueueObserver shares one read-only observer across viewers of a peer's FIFO.
// It never restores the queue or changes the local worker's expected snapshot.
type QueueObserver struct {
	store  *turnqueue.PendingStore
	id     string
	queue  *turnqueue.Session[*Turn]
	stream *turnqueue.Stream

	mu    sync.Mutex
	watch *queueWatch
}

type queueWatch struct {
	saved   []turnqueue.PendingTurn
	refresh bool
	viewers int
	cancel  context.CancelFunc
}

func NewQueueObserver(store *turnqueue.PendingStore, id string, queue *turnqueue.Session[*Turn], stream *turnqueue.Stream) *QueueObserver {
	return &QueueObserver{store: store, id: id, queue: queue, stream: stream}
}

// Subscribe delivers the queue state, then the local worker's replay and live events.
func (o *QueueObserver) Subscribe(after int, live func(map[string]any, bool), session func(map[string]any)) (<-chan turnqueue.Event, func(), error) {
	// Read storage outside the stream lock. A concurrent local activation or
	// completion takes precedence over this read when registering the viewer.
	before := o.queue.Snapshot()
	var saved []turnqueue.PendingTurn
	var peer turnqueue.Snapshot
	if !before.Busy && before.Waiting == 0 {
		var err error
		saved, peer, err = o.readSnapshot(context.Background(), before)
		if err != nil {
			return nil, nil, err
		}
	}
	ch, unsub := o.stream.Subscribe(func() (map[string]any, bool) {
		local := o.queue.Snapshot()
		state := local.QueueState()
		if len(saved) > 0 && local.Revision == before.Revision {
			state = peer.QueueState()
		}
		live(state, local.Busy)
		session(state)
		return state, local.Busy
	}, after)
	stop := o.observe(before, saved)
	return ch, sync.OnceFunc(func() {
		stop()
		unsub()
	}), nil
}

func (o *QueueObserver) readSnapshot(ctx context.Context, snapshot turnqueue.Snapshot) ([]turnqueue.PendingTurn, turnqueue.Snapshot, error) {
	rows, err := o.store.ReadQueue(ctx, o.id, true)
	if err != nil {
		return nil, snapshot, err
	}
	snapshot.Items = make([]map[string]any, 0, len(rows))
	for i, row := range rows {
		var q Turn
		if json.Unmarshal(row.Payload, &q) != nil || q.ID != row.ID {
			return nil, snapshot, errors.New("invalid saved queue item")
		}
		rows[i].Payload = nil
		if row.Started {
			snapshot.Busy, snapshot.ActiveItem = true, turnView(&q).Frame()
		} else {
			snapshot.Items = append(snapshot.Items, turnView(&q).Frame())
		}
	}
	snapshot.Waiting = len(snapshot.Items)
	return rows, snapshot, nil
}

func (o *QueueObserver) observe(before turnqueue.Snapshot, saved []turnqueue.PendingTurn) func() {
	o.mu.Lock()
	defer o.mu.Unlock()
	w := o.watch
	if w == nil {
		ctx, cancel := context.WithCancel(context.Background())
		w = &queueWatch{cancel: cancel, saved: saved}
		o.watch = w
		go o.followQueue(ctx, w, before.Revision)
	} else if !sameQueue(w.saved, saved) {
		// This viewer may have seen a short-lived turn between two polls.
		// Even a return to the old snapshot must now be broadcast.
		w.refresh = true
	}
	w.viewers++
	return func() {
		o.mu.Lock()
		defer o.mu.Unlock()
		w.viewers--
		if w.viewers == 0 && o.watch == w {
			o.watch = nil
			w.cancel()
		}
	}
}

func sameQueue(a, b []turnqueue.PendingTurn) bool {
	return slices.EqualFunc(a, b, func(a, b turnqueue.PendingTurn) bool { return a.ID == b.ID && a.Started == b.Started })
}

// Watch for the full subscription lifetime, including gaps between peer
// turns. A local worker already publishes every queue transition itself.
func (o *QueueObserver) followQueue(ctx context.Context, w *queueWatch, revision uint64) {
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
		before := o.queue.Snapshot()
		if before.Busy || before.Waiting != 0 || !o.queue.Idle() {
			continue
		}
		current, err := o.store.ReadQueue(ctx, o.id, false)
		if err != nil {
			continue
		}
		o.mu.Lock()
		if before.Revision != revision {
			revision = before.Revision
			w.saved = nil
		}
		changed := w.refresh || !sameQueue(w.saved, current)
		w.refresh = false
		o.mu.Unlock()
		if !changed {
			continue
		}
		rows, next, err := o.readSnapshot(ctx, before)
		if err != nil || o.queue.Snapshot().Revision != revision || !o.queue.Idle() {
			o.mu.Lock()
			w.refresh = true
			o.mu.Unlock()
			continue
		}
		if ctx.Err() != nil {
			return
		}
		o.mu.Lock()
		w.saved = rows
		o.mu.Unlock()
		o.stream.Session(turnqueue.EventQueueState, next.QueueState(), turnqueue.KeepNone)
	}
}
