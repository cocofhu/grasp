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
	revision uint64
	viewers  int
	cancel   context.CancelFunc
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
	var observing bool
	ch, unsub := o.stream.Subscribe(func() (map[string]any, bool) {
		local := o.queue.Snapshot()
		state := local.QueueState()
		if len(saved) > 0 && local.Revision == before.Revision {
			observing = true
			state = peer.QueueState()
		}
		live(state, local.Busy)
		session(state)
		return state, local.Busy
	}, after)
	if !observing {
		return ch, unsub, nil
	}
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
	if w == nil || w.revision < before.Revision {
		if w != nil {
			w.cancel()
		}
		ctx, cancel := context.WithCancel(context.Background())
		w = &queueWatch{cancel: cancel, revision: before.Revision}
		o.watch = w
		go func() {
			defer cancel()
			o.followQueue(ctx, before, saved)
			o.mu.Lock()
			defer o.mu.Unlock()
			if o.watch == w {
				o.watch = nil
			}
		}()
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

func (o *QueueObserver) followQueue(ctx context.Context, before turnqueue.Snapshot, saved []turnqueue.PendingTurn) {
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	same := func(a, b turnqueue.PendingTurn) bool { return a.ID == b.ID && a.Started == b.Started }
	for len(saved) > 0 {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
		if o.queue.Snapshot().Revision != before.Revision {
			return
		}
		current, err := o.store.ReadQueue(ctx, o.id, false)
		if err != nil || slices.EqualFunc(saved, current, same) {
			continue
		}
		rows, next, err := o.readSnapshot(ctx, before)
		if err != nil {
			continue
		}
		if ctx.Err() != nil || o.queue.Snapshot().Revision != before.Revision {
			return
		}
		o.stream.Session(turnqueue.EventQueueState, next.QueueState(), turnqueue.KeepNone)
		saved = rows
	}
}
