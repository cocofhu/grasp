package conversationops

import (
	"context"
	"slices"
	"sync"

	turnqueue "github.com/cocofhu/grasp/plugins/conversation/queue"
	conversationapi "github.com/cocofhu/grasp/plugins/conversation/records/api"
)

// QueueObserver shares one read-only observer across viewers of a peer's FIFO.
// It never restores the queue or changes the local worker's expected snapshot.
type QueueObserver struct {
	ReadVersion func(context.Context, string) (*conversationapi.Session, error)
	store       *turnqueue.PendingStore
	id          string
	queue       *turnqueue.Session[*Turn]
	stream      *turnqueue.Stream

	catchupMu sync.Mutex
	mu        sync.Mutex
	watch     *queueWatch
}

type queueWatch struct {
	reviewID string
	saved    []turnqueue.PendingTurn
	version  *conversationapi.Session
	refresh  bool
	viewers  int
	cancel   context.CancelFunc
}

func NewQueueObserver(store *turnqueue.PendingStore, id string, queue *turnqueue.Session[*Turn], stream *turnqueue.Stream) *QueueObserver {
	return &QueueObserver{store: store, id: id, queue: queue, stream: stream}
}

// Subscribe delivers the queue state, then the local worker's replay and live events.
func (o *QueueObserver) Subscribe(after int, initial *conversationapi.Session, live func(map[string]any, bool), session func(map[string]any)) (<-chan turnqueue.Event, func(), error) {
	// A peer frame is either replayable before the FIFO read or delivered
	// live after registration. Other viewers cannot advance the cursor in between.
	o.catchupMu.Lock()
	defer o.catchupMu.Unlock()
	before, saved, peer, matched, err := o.replaySnapshot(context.Background())
	if err != nil {
		return nil, nil, err
	}
	ch, unsub := o.stream.Subscribe(func() (map[string]any, bool) {
		local := o.queue.Snapshot()
		state := local.QueueState()
		if saved != nil && local.Revision == before.Revision {
			state = peer.QueueState()
		}
		live(state, local.Busy)
		session(state)
		return state, local.Busy || local.Revision == before.Revision && matched
	}, after)
	before.Review = peer.Review
	stop := o.observe(before, saved, initial)
	return ch, sync.OnceFunc(func() {
		stop()
		unsub()
	}), nil
}

// Catch-up and the FIFO read are separate snapshots. A peer may have
// changed owners between them. Retry once, then rely on live catch-up if
// the new owner's begin frame is still in flight.
func (o *QueueObserver) replaySnapshot(ctx context.Context) (before turnqueue.Snapshot, saved []turnqueue.PendingTurn, peer turnqueue.Snapshot, matched bool, err error) {
	for range 2 {
		if err = o.stream.CatchUpQueue(ctx, o.queue.Snapshot); err != nil {
			return
		}
		before = o.queue.Snapshot()
		if before.Busy || o.store == nil {
			saved = nil
			return
		}
		saved, peer, err = o.readSnapshot(ctx, before)
		if err != nil || !peer.Busy {
			return
		}
		matched, err = o.stream.MatchesActivation(ctx, saved[0])
		saved[0].Payload = nil
		if err != nil || matched {
			return
		}
	}
	return
}

func (o *QueueObserver) readSnapshot(ctx context.Context, snapshot turnqueue.Snapshot) ([]turnqueue.PendingTurn, turnqueue.Snapshot, error) {
	rows, err := o.store.ReadQueue(ctx, o.id, true)
	if err != nil {
		return nil, snapshot, err
	}
	turns, err := decodeSavedQueue(rows)
	if err != nil {
		return nil, snapshot, err
	}
	snapshot.Items = make([]map[string]any, 0, len(rows))
	for i, q := range turns {
		if rows[i].Started {
			snapshot.Busy, snapshot.ActiveItem = true, turnView(q).Frame()
		} else {
			rows[i].Payload = nil
			item := turnView(q).Frame()
			if rows[0].Started {
				switch rows[0].ID {
				case q.SteerTargetID:
					item["steer"] = string(turnqueue.SteerMarkPending)
				case q.QueuedFor:
					item["steer"] = string(turnqueue.SteerMarkQueued)
				}
			}
			snapshot.Items = append(snapshot.Items, item)
		}
	}
	snapshot.Waiting = len(snapshot.Items)
	if !snapshot.Busy {
		snapshot.Review, err = o.store.ActionReview(ctx, o.id)
	}
	return rows, snapshot, err
}

func (o *QueueObserver) observe(before turnqueue.Snapshot, saved []turnqueue.PendingTurn, initial *conversationapi.Session) func() {
	o.mu.Lock()
	defer o.mu.Unlock()
	var reviewID string
	if before.Review != nil {
		reviewID = before.Review.TurnID
	}
	w := o.watch
	if w == nil {
		ctx, cancel := context.WithCancel(context.Background())
		w = &queueWatch{cancel: cancel, saved: saved, version: initial, reviewID: reviewID}
		o.watch = w
		go o.followQueue(ctx, w, before.Revision)
		o.watchArtifacts(ctx)
	} else if w.reviewID != reviewID || !sameQueue(w.saved, saved) || historyChanged(w.version, initial) || sessionChanged(w.version, initial) || settingsChanged(w.version, initial) {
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
	return slices.EqualFunc(a, b, func(a, b turnqueue.PendingTurn) bool {
		return a.ID == b.ID && a.Started == b.Started && (a.Started || a.PayloadRef == b.PayloadRef)
	})
}

func historyChanged(a, b *conversationapi.Session) bool {
	return a != nil && b != nil && a.HistoryRevision != b.HistoryRevision
}

func sessionChanged(a, b *conversationapi.Session) bool {
	return a != nil && b != nil && (a.ChatVersion != b.ChatVersion || a.Status != b.Status ||
		a.SandboxID != b.SandboxID || a.WorkspaceDeleted != b.WorkspaceDeleted)
}

func settingsChanged(a, b *conversationapi.Session) bool {
	return a != nil && b != nil && (a.Title != b.Title || a.CurrentConfigurationID != b.CurrentConfigurationID ||
		a.CurrentModelID != b.CurrentModelID || a.CurrentReasoningEffort != b.CurrentReasoningEffort ||
		a.CurrentServiceTier != b.CurrentServiceTier)
}

// Compare every field before advancing the shared version. A history
// update and a model change on another node can arrive in the same poll.
func (w *queueWatch) changes(next *conversationapi.Session) (history, details bool) {
	lifecycle := sessionChanged(w.version, next)
	return lifecycle || historyChanged(w.version, next), lifecycle || settingsChanged(w.version, next)
}

func (o *QueueObserver) notifyLiveChanges(ctx context.Context, w *queueWatch) {
	if o.ReadVersion == nil {
		return
	}
	version, err := o.ReadVersion(ctx, o.id)
	if err != nil || version == nil {
		return
	}
	o.mu.Lock()
	history, details := w.changes(version)
	w.version = version
	o.mu.Unlock()
	if history || details {
		o.publishState(o.queue.Snapshot(), history, details)
	}
}

// Watch for the full subscription lifetime, including gaps between peer
// turns. A local worker already publishes every queue transition itself.
func (o *QueueObserver) followQueue(ctx context.Context, w *queueWatch, revision uint64) {
	for range o.store.Poll(ctx, o.id) {
		before := o.queue.Snapshot()
		o.catchupMu.Lock()
		err := o.stream.CatchUpQueue(ctx, o.queue.Snapshot)
		o.catchupMu.Unlock()
		if err != nil {
			continue
		}
		if before.Busy {
			o.notifyLiveChanges(ctx, w)
			continue
		}
		var version *conversationapi.Session
		if o.ReadVersion != nil {
			var err error
			version, err = o.ReadVersion(ctx, o.id)
			if err != nil {
				continue
			}
			if version == nil {
				state := before.QueueState()
				state["sessionDeleted"] = true
				o.stream.Session(turnqueue.EventQueueState, state, turnqueue.KeepFinal)
				return
			}
		}
		current, err := o.store.ReadQueue(ctx, o.id, false)
		if err != nil {
			continue
		}
		review, err := o.store.ActionReview(ctx, o.id)
		if err != nil {
			continue
		}
		var reviewID string
		if review != nil {
			reviewID = review.TurnID
		}
		o.mu.Lock()
		if before.Revision != revision || w.reviewID != reviewID {
			revision = before.Revision
			w.refresh = true
		}
		history, details := w.changes(version)
		changed := w.refresh || history || details || !sameQueue(w.saved, current)
		w.refresh = false
		o.mu.Unlock()
		if !changed {
			continue
		}
		o.publishSnapshot(ctx, w, before, version, history, details)
	}
}

func (o *QueueObserver) publishSnapshot(ctx context.Context, w *queueWatch, before turnqueue.Snapshot, version *conversationapi.Session, history, details bool) {
	rows, next, err := o.readSnapshot(ctx, before)
	if len(rows) > 0 {
		rows[0].Payload = nil
	}
	if err != nil || o.queue.Snapshot().Revision != before.Revision {
		o.mu.Lock()
		w.refresh = true
		o.mu.Unlock()
		return
	}
	if ctx.Err() != nil {
		return
	}
	o.mu.Lock()
	w.saved, w.version = rows, version
	w.reviewID = ""
	if next.Review != nil {
		w.reviewID = next.Review.TurnID
	}
	o.mu.Unlock()
	o.publishState(next, history, details)
}

func (o *QueueObserver) publishState(next turnqueue.Snapshot, history, details bool) {
	state := next.QueueState()
	if history {
		state["historyChanged"] = true
	}
	if details {
		state["sessionChanged"] = true
	}
	o.stream.Session(turnqueue.EventQueueState, state, turnqueue.KeepNone)
}

// ArtifactWakeKey separates durable resource invalidations from queue wakeups.
func ArtifactWakeKey(id string) string { return "artifact:" + id }

// One listener per watched conversation, shared by all WebSocket subscribers.
// Redis is only a hint. No file contents or permissions cross the bus.
func (o *QueueObserver) watchArtifacts(ctx context.Context) {
	hints, release := o.store.Watch(ArtifactWakeKey(o.id))
	if hints == nil {
		release()
		return
	}
	go func() {
		defer release()
		for {
			select {
			case <-ctx.Done():
				return
			case _, ok := <-hints:
				if !ok {
					return
				}
				o.stream.Session(turnqueue.EventArtifact, map[string]any{"action": "changed"}, turnqueue.KeepNone)
			}
		}
	}()
}
