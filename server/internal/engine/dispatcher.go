package engine

import (
	"errors"
	"time"

	"github.com/cocofhu/grasp/internal/models"

	"github.com/rs/zerolog/log"
	"gorm.io/gorm"
)

// dispatchPoll is a safety net: even without an explicit wake (e.g. a missed
// signal or a transient DB error on a prior drain) the dispatcher re-checks the
// queued backlog periodically.
const dispatchPoll = 5 * time.Second

// dispatch is the single scheduler goroutine. It admits queued runs up to the
// concurrency limit (Priority DESC → FIFO), blocking on
// the wake channel between drains. Being the sole admitter keeps admission
// strictly ordered.
func (e *Engine) dispatch() {
	for {
		e.drainQueue()
		select {
		case <-e.stop:
			return
		case <-e.wake:
		case <-time.After(dispatchPoll):
		}
	}
}

// drainQueue admits as many queued runs as free concurrency slots allow, in
// Priority DESC → created_at ASC → id ASC order,
// then returns (either at capacity or with the queue empty).
func (e *Engine) drainQueue() {
	for {
		// Hold the halt read lock from the halt check through the claim and
		// the driver spawn. Once Halt returns, no queued run can be promoted
		// any more, and every admitted driver is already visible to
		// maintenance. Releasing the lock before the claim (as before) let a
		// tick that passed the check claim a run queued after Halt returned.
		e.haltMu.RLock()
		if e.halted || !e.sem.TryAcquire() {
			e.haltMu.RUnlock()
			return // at capacity; a Release + wake will resume draining
		}
		runID, ok := e.claimNextQueued()
		if ok {
			e.admissionMu.Lock()
			e.active[runID] = true
			e.admissionMu.Unlock()
			go e.runAdmitted(runID)
		}
		e.haltMu.RUnlock()
		if !ok {
			e.sem.Release()
			return // nothing admittable right now
		}
	}
}

// claimNextQueued uses a guarded update to avoid admitting a cancelled run.
func (e *Engine) claimNextQueued() (string, bool) {
	queue := e.queuedRuns()
	var head models.Run
	if err := queue.
		Order("priority desc, created_at asc, id asc").First(&head).Error; err != nil {
		// ErrRecordNotFound simply means the queue is empty (expected, silent).
		// Any other error is a transient DB fault: the run stays "queued" and
		// the 5s poll retries, but surface it so a persistent fault (which would
		// stall all admission) is diagnosable instead of silently starving.
		if !errors.Is(err, gorm.ErrRecordNotFound) {
			log.Error().Err(err).Msg("dispatcher: claim next queued run failed (will retry)")
		}
		return "", false
	}

	run := head
	updates := map[string]any{"status": string(models.RunStatusRunning)}
	if run.StartedAt.IsZero() {
		updates["started_at"] = time.Now()
	}
	res := e.db.Model(&models.Run{}).Where("id = ? AND status = ?", run.ID, models.RunStatusQueued).
		Updates(updates)
	if res.Error != nil {
		log.Error().Str("run_id", run.ID).Err(res.Error).Msg("dispatcher: claim update failed (will retry)")
		return "", false
	}
	if res.RowsAffected == 0 {
		return "", false // lost the row (cancelled / claimed elsewhere)
	}
	run.Status = models.RunStatusRunning
	e.sessionChanged(run)
	return run.ID, true
}

func (e *Engine) queuedRuns() *gorm.DB {
	now := time.Now()
	e.admissionMu.Lock()
	// A reply can wake a run before its previous driver has returned.
	var deferred []string
	for id := range e.active {
		deferred = append(deferred, id)
	}
	for id, until := range e.deferredSessions {
		if now.Before(until) {
			deferred = append(deferred, id)
		} else {
			delete(e.deferredSessions, id)
		}
	}
	e.admissionMu.Unlock()

	queue := e.db.Where("execution_version = ? AND status = ?", models.RunExecutionSession, models.RunStatusQueued)
	if len(deferred) != 0 {
		queue = queue.Where("id NOT IN ?", deferred)
	}
	return queue.Session(&gorm.Session{})
}

func (e *Engine) deferSessionAdmission(id string) {
	e.admissionMu.Lock()
	defer e.admissionMu.Unlock()
	if e.deferredSessions == nil {
		e.deferredSessions = make(map[string]time.Time)
	}
	e.deferredSessions[id] = time.Now().Add(dispatchPoll)
}

// signalDispatch wakes the dispatcher without blocking (buffered, coalescing).
func (e *Engine) signalDispatch() {
	select {
	case e.wake <- struct{}{}:
	default:
	}
}
