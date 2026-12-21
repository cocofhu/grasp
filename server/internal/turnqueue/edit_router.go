package turnqueue

import (
	"context"
	"maps"
	"slices"
	"sync"
	"time"

	"gorm.io/gorm"

	turnqueueschema "github.com/cocofhu/grasp/internal/turnqueue/schema"
)

// A controller shares one poller across all its FIFOs. No database probe is
// needed when there are no waiters. Never hold the directory lock across a
// queue lock, a database read or an Agent call.
type editRouter struct {
	mu      sync.Mutex
	workers map[string]*editWorker
	running bool
}

type editWorker struct {
	session string
	waiting func() bool
	apply   func(turnqueueschema.ChatQueueEdit) (SteerOutcome, error)
}

// ServeEdits follows the lifetime of the durable activation lock. The
// activation and deadline are checked again under the queue's mutation lock.
func (s *Session[T]) ServeEdits(p *PendingStore, key, claim string, owner func(T) string) func() {
	if !p.enabled() || p.edits == nil || claim == "" {
		return func() {}
	}
	worker := &editWorker{session: key}
	worker.waiting = func() bool {
		if !s.mu.TryLock() {
			return false
		}
		defer s.mu.Unlock()
		return s.hasActive && owner(s.active) == claim && len(s.queue) > 0
	}
	worker.apply = func(edit turnqueueschema.ChatQueueEdit) (SteerOutcome, error) {
		accepts := func(active T) bool { return owner(active) == claim && time.Now().UnixMilli() < edit.ExpiresAt }
		if len(edit.ItemIDs) > 0 {
			switch EditAction(edit.Action) {
			case EditRemove:
				return SteerOutcomeUnset, s.remove(edit.ItemIDs[0], accepts)
			case EditReorder:
				return SteerOutcomeUnset, s.reorder(edit.ItemIDs, accepts)
			case EditSteer:
				return s.steer(context.Background(), edit.ItemIDs[0], accepts)
			}
		}
		return SteerOutcomeUnset, ErrQueueReplaced
	}
	r := p.edits
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.workers == nil {
		r.workers = make(map[string]*editWorker)
	}
	r.workers[claim] = worker
	if !r.running {
		r.running = true
		go r.poll(p.db)
	}
	return func() {
		r.mu.Lock()
		if r.workers[claim] == worker {
			delete(r.workers, claim)
		}
		r.mu.Unlock()
	}
}

func (r *editRouter) poll(db *gorm.DB) {
	tick := time.NewTicker(150 * time.Millisecond)
	defer tick.Stop()
	for range tick.C {
		r.mu.Lock()
		if len(r.workers) == 0 {
			r.running = false
			r.mu.Unlock()
			return
		}
		workers := maps.Clone(r.workers)
		r.mu.Unlock()
		var claims []string
		for claim, worker := range workers {
			if worker.waiting() {
				claims = append(claims, claim)
			}
		}
		for batch := range slices.Chunk(claims, 256) {
			var edits []turnqueueschema.ChatQueueEdit
			if err := db.Where("claim IN ? AND taken = ? AND expires_at > ?", batch, false, time.Now().UnixMilli()).Order("expires_at asc").Limit(64).Find(&edits).Error; err != nil {
				continue
			}
			for _, edit := range edits {
				if w := workers[edit.Claim]; w != nil && w.session == edit.SessionID {
					takeEdit(db, w, edit)
				}
			}
		}
	}
}

func takeEdit(conn *gorm.DB, w *editWorker, edit turnqueueschema.ChatQueueEdit) {
	// A caller may withdraw an unclaimed request. The conditional update
	// serializes acceptance against expiry and any overlapping poll.
	db := conn.Model(&turnqueueschema.ChatQueueEdit{}).Where("id = ?", edit.ID)
	taken := db.Session(&gorm.Session{}).Where("taken = ? AND expires_at > ?", false, time.Now().UnixMilli()).Update("taken", true)
	if taken.Error != nil || taken.RowsAffected != 1 {
		return
	}
	go func() {
		out, err := w.apply(edit)
		result := map[string]any{"done": true, "applied": err == nil, "steer_outcome": string(out)}
		for attempt := 0; attempt < 3; attempt++ {
			if db.Session(&gorm.Session{}).Updates(result).Error == nil {
				return
			}
			time.Sleep(25 * time.Millisecond)
		}
	}()
}
