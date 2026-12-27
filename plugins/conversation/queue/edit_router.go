package turnqueue

import (
	"context"
	"maps"
	"slices"
	"sync"
	"time"

	"gorm.io/gorm"

	turnqueueschema "github.com/cocofhu/grasp/plugins/conversation/queue/schema"
)

// A controller shares one poller across all its FIFOs. An active worker can receive
// a cancellation or a new input even when there are no waiters. Never hold the directory lock across a
// queue lock, a database read or an Agent call.
type editRouter struct {
	mu      sync.Mutex
	workers map[string]*editWorker
	running bool
	closed  bool
	cancel  context.CancelFunc
	tasks   sync.WaitGroup
}

type editWorker struct {
	session string
	waiting func() bool
	apply   func(context.Context, turnqueueschema.ChatQueueEdit) (SteerOutcome, error)
}

// editGuard checks the addressed activation under the mutation lock. Local
// operations have no remote deadline or claim to validate.
type editGuard[T any] func(T) error

func (g editGuard[T]) check(active T, present bool) error {
	if g == nil {
		return nil
	}
	if !present {
		return ErrQueueReplaced
	}
	return g(active)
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
		return s.hasActive && owner(s.active) == claim
	}
	worker.apply = func(ctx context.Context, edit turnqueueschema.ChatQueueEdit) (SteerOutcome, error) {
		return s.applyEdit(ctx, p, edit, func(active T) error {
			if err := ctx.Err(); err != nil {
				return err
			}
			if owner(active) != claim {
				return ErrQueueReplaced
			}
			db := p.db.WithContext(ctx)
			if edit.Action == int(editCancel) {
				if err := s.checkCancelLocked(db, active, edit); err != nil {
					return err
				}
			}
			now, err := databaseMillis(db)
			if err != nil {
				return err
			}
			if now >= edit.ExpiresAt {
				return ErrEditExpired
			}
			return nil
		})
	}
	r := p.edits
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.closed {
		return func() {}
	}
	if r.workers == nil {
		r.workers = make(map[string]*editWorker)
	}
	r.workers[claim] = worker
	if !r.running {
		r.running = true
		ctx, cancel := context.WithCancel(context.Background())
		r.cancel = cancel
		r.tasks.Go(func() {
			defer cancel()
			r.poll(ctx, p.db)
		})
	}
	return func() {
		r.mu.Lock()
		if r.workers[claim] == worker {
			delete(r.workers, claim)
		}
		r.mu.Unlock()
	}
}

// Verify durable ownership before interrupting even a steer. A lost lease
// only detaches this observer. A stale message cannot retire a successor.
func (s *Session[T]) checkCancelLocked(db *gorm.DB, active T, edit turnqueueschema.ChatQueueEdit) error {
	if s.cfg.View(active).ID != edit.ItemIDs[0] {
		return ErrQueueReplaced
	}
	owned, err := ownsTurn(db, edit.SessionID, edit.ItemIDs[0], edit.Claim)
	if err == nil && !owned {
		err = ErrQueueReplaced
		s.retireReplacedLocked(err)
	}
	return err
}

func (s *Session[T]) applyEdit(ctx context.Context, p *PendingStore, edit turnqueueschema.ChatQueueEdit, guard editGuard[T]) (SteerOutcome, error) {
	if len(edit.ItemIDs) == 0 {
		return SteerOutcomeUnset, ErrItemIDsRequired
	}
	switch EditAction(edit.Action) {
	case editAppend:
		return SteerOutcomeUnset, s.applyAdmission(ctx, p, edit, guard)
	case editCancel, editClose:
		closeSession := edit.Action == int(editClose)
		if !closeSession && !validCancelEdit(edit) {
			return SteerOutcomeUnset, ErrItemIDRequired
		}
		ok, err := s.cancel(closeSession, edit.ItemIDs[0], guard)
		if !ok && err == nil {
			err = ErrQueueReplaced
		}
		return SteerOutcomeUnset, err
	case EditRemove:
		return SteerOutcomeUnset, s.remove(ctx, edit.ItemIDs[0], guard)
	case EditReorder:
		return SteerOutcomeUnset, s.reorder(ctx, edit.ItemIDs, guard)
	case EditSteer:
		return s.steer(ctx, edit.ItemIDs[0], guard.check)
	}
	return SteerOutcomeUnset, errEditUnknown
}

// StopEdits stops this controller's poller and drains accepted work before
// storage closes. Fenced stores and queues share the same router. Never wait
// in the claim-release callback: the caller can hold the queue lock there.
func (p *PendingStore) StopEdits() {
	if p == nil || p.edits == nil {
		return
	}
	r := p.edits
	r.mu.Lock()
	r.closed = true
	clear(r.workers)
	if r.cancel != nil {
		r.cancel()
	}
	r.mu.Unlock()
	r.tasks.Wait()
}

func (r *editRouter) poll(ctx context.Context, db *gorm.DB) {
	tick := time.NewTicker(150 * time.Millisecond)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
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
			if err := db.WithContext(ctx).Where("claim IN ? AND taken = ? AND expires_at > "+clockMillis(db), batch, false).Order("expires_at asc").Limit(64).Find(&edits).Error; err != nil {
				continue
			}
			for _, edit := range edits {
				if w := workers[edit.Claim]; w != nil && w.session == edit.SessionID {
					r.takeEdit(ctx, db, w, edit)
				}
			}
		}
	}
}

func (r *editRouter) takeEdit(ctx context.Context, conn *gorm.DB, w *editWorker, edit turnqueueschema.ChatQueueEdit) {
	// A caller may withdraw an unclaimed request. The conditional update
	// serializes acceptance against expiry and any overlapping poll.
	db := conn.Model(&turnqueueschema.ChatQueueEdit{}).Where("id = ?", edit.ID)
	taken := db.WithContext(ctx).Where("taken = ? AND expires_at > "+clockMillis(db), false).Update("taken", true)
	if taken.Error != nil || taken.RowsAffected != 1 {
		return
	}
	// The poller itself is tracked until all dispatches have been added.
	// Use the original DB context to acknowledge an edit even on shutdown.
	r.tasks.Go(func() {
		out, err := w.apply(ctx, edit)
		result := map[string]any{"done": true}
		if err != nil {
			result["error_code"] = editErrorCode(err)
		} else if edit.Action == int(EditSteer) {
			result["steer_outcome"] = string(out)
		}
		for range 3 {
			if db.Session(&gorm.Session{}).Updates(result).Error == nil {
				return
			}
			time.Sleep(25 * time.Millisecond)
		}
	})
}
