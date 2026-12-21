package turnqueue

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"
)

// SteerResult is a runtime's answer to adding a pending item to its running
// turn (Config.SteerTurn).
type SteerResult int

const (
	// SteerRejected: the running turn cannot take input at all (the agent
	// does not support it). The turn is interrupted and the item runs next.
	SteerRejected SteerResult = iota
	// SteerJoined: the running turn took the item, which leaves the queue.
	SteerJoined
	// SteerDeferred: the item cannot reach the turn, which must not be
	// interrupted either: it already finished, or it has not reached its agent
	// yet (interrupting would drop it unseen). The item runs next.
	SteerDeferred
	// SteerDeclined: the agent handed the item back, or delivery failed,
	// while the turn goes on. The turn is left to finish and the item runs
	// right after it.
	SteerDeclined
)

// steerTurnEndGrace bounds a delivery once the active turn has ended. The
// runtime answers by the end of its turn; this covers an answer lost in
// transit and exceeds the sandbox client's own wait for it. A var so tests
// can shrink it.
var steerTurnEndGrace = 20 * time.Second

// ErrItemActive is returned by Steer for the item that is already running.
var ErrItemActive = errors.New("item is already running")

// Steer handles the pending item id now instead of in queue order: the active
// turn's runtime takes it when it can (Config.SteerTurn). Otherwise the item
// moves to the head of the queue: a turn that cannot take input at all is
// interrupted, so the item runs as soon as it settles; a turn that handed the
// item back finishes first.
//
// The runtime may take the item only at the turn's next step, so delivery
// lasts as long as the active turn does (plus steerTurnEndGrace). Meanwhile
// the item is marked SteerMarkPending in queue_state.
//
// The whole exchange holds the transition gate. The active turn therefore
// cannot be replaced meanwhile, and the pump cannot start the item as a turn
// of its own while it is being delivered into the current one. A cancel of
// that turn ends the delivery instead of waiting for it, and so does the end
// of ctx; unless the runtime already took the item, it then stays at the head
// of the queue without interrupting the turn, for a cancel to keep or drop.
func (s *Session[T]) Steer(ctx context.Context, id string) (SteerOutcome, error) {
	return s.steer(ctx, id, nil)
}

func (s *Session[T]) steer(ctx context.Context, id string, accepts func(T) bool) (SteerOutcome, error) {
	id = strings.TrimSpace(id)
	if id == "" {
		return SteerOutcomeUnset, ErrItemIDRequired
	}
	if frame := s.markSteerPending(id); frame != nil {
		s.publish(*frame)
	}
	outcome, frame, err := s.steerGated(ctx, id, accepts)
	if frame == nil && err != nil {
		frame = s.clearSteerPending(id)
	}
	// Like cancel: a slow viewer must not hold the gate.
	if frame != nil {
		s.publish(*frame)
	}
	if err != nil {
		return SteerOutcomeUnset, err
	}
	return outcome, nil
}

// markSteerPending marks id as being offered to the active turn and returns
// the queue_state to publish, or nil when no delivery will be attempted.
func (s *Session[T]) markSteerPending(id string) *sessionFrame {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.hasActive || s.cfg.SteerTurn == nil || s.indexLocked(id) < 0 {
		return nil
	}
	if s.steerMarks == nil {
		s.steerMarks = map[string]SteerMark{}
	}
	s.steerMarks[id] = SteerMarkPending
	frame := s.queueFrameLocked(s.hasActive)
	return &frame
}

// clearSteerPending drops a pending mark Steer left behind when it failed.
func (s *Session[T]) clearSteerPending(id string) *sessionFrame {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.steerMarks[id] != SteerMarkPending {
		return nil
	}
	delete(s.steerMarks, id)
	frame := s.queueFrameLocked(s.hasActive)
	return &frame
}

// steerGated is Steer under the transition gate. The frame, when set, is
// published once the gate is released.
func (s *Session[T]) steerGated(ctx context.Context, id string, accepts func(T) bool) (SteerOutcome, *sessionFrame, error) {
	s.transitionMu.Lock()
	defer s.transitionMu.Unlock()

	s.mu.Lock()
	if accepts != nil && (!s.hasActive || !accepts(s.active)) {
		s.mu.Unlock()
		return SteerOutcomeUnset, nil, ErrQueueReplaced
	}
	if s.hasActive && s.cfg.View(s.active).ID == id {
		s.mu.Unlock()
		return SteerOutcomeUnset, nil, ErrItemActive
	}
	idx := s.indexLocked(id)
	if idx < 0 {
		s.mu.Unlock()
		return SteerOutcomeUnset, nil, ErrNotFound
	}
	item, active, hasActive, turn := s.queue[idx], s.active, s.hasActive, s.turnCtx
	// Once sent, input may land whatever the caller does; giving up on the
	// answer would run it a second time. Only cancel and the end of the turn
	// stop the delivery.
	deliverCtx, stop := context.WithCancel(context.WithoutCancel(ctx))
	defer stop()
	s.steerStop = stop
	s.mu.Unlock()

	result := SteerRejected
	var claimed bool
	var claimErr error
	if hasActive && s.cfg.SteerTurn != nil {
		if turn != nil {
			grace := steerTurnEndGrace
			defer context.AfterFunc(turn, func() { time.AfterFunc(grace, stop) })()
		}
		claim := func(marked T) bool {
			claimErr = s.claimSteer(id, marked)
			claimed = claimErr == nil
			return claimed
		}
		if err := guardTurn(func() { result = s.cfg.SteerTurn(deliverCtx, active, item, claim) }); err != nil {
			result = SteerRejected
		}
	}

	s.mu.Lock()
	s.steerStop = nil
	s.steerClaimID = ""
	if claimErr != nil {
		s.mu.Unlock()
		return SteerOutcomeUnset, nil, claimErr
	}
	if result != SteerJoined && deliverCtx.Err() != nil {
		result = SteerDeferred
	}
	delete(s.steerMarks, id)
	// Remove does not take the gate; the item may have left meanwhile.
	if idx = s.indexLocked(id); idx < 0 {
		frame := s.queueFrameLocked(s.hasActive)
		s.mu.Unlock()
		if result == SteerJoined {
			return SteerOutcomeJoined, &frame, nil
		}
		return SteerOutcomeUnset, &frame, ErrNotFound
	}
	if claimed {
		// A handback restores the original value even if moving it to the
		// front fails. The pump persists its start before it can execute.
		s.queue[idx] = item
	}
	outcome, err := s.applySteerLocked(id, idx, item, result)
	interrupt := err == nil && hasActive && result == SteerRejected
	var cancelFn context.CancelFunc
	if interrupt {
		s.cancelRequested = true
		cancelFn = s.cancelFn
	}
	frame := s.queueFrameLocked(s.hasActive)
	state := s.persistStateLocked()
	s.mu.Unlock()

	if result == SteerJoined || (claimed && err != nil) {
		// A failed promotion leaves the old order in place. Retry just the
		// release so a known handback survives a transient write failure.
		s.finishPersist(state)
	}
	if interrupt {
		if cancelFn != nil {
			cancelFn()
		}
		if s.cfg.CancelTurn != nil {
			s.cfg.CancelTurn()
		}
	}
	return outcome, &frame, err
}

// claimSteer replaces the waiter with an immutable delivery intent. Concurrent
// queue edits now carry this intent in every snapshot until the Agent replies.
// Remove can win until the claim commits under the same mutex.
func (s *Session[T]) claimSteer(id string, marked T) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	idx := s.indexLocked(id)
	if idx < 0 || s.cfg.View(marked).ID != id {
		return ErrNotFound
	}
	if s.cfg.Persist != nil {
		next := slices.Clone(s.queue)
		next[idx] = marked
		if err := s.replacePendingLocked(next); err != nil {
			return err
		}
		// Reserve the saved revision without publishing the private marker.
		s.revision++
	}
	s.steerClaimID = id
	return nil
}

// applySteerLocked removes a delivered item or commits its new position
// before the active turn can be interrupted.
func (s *Session[T]) applySteerLocked(id string, idx int, item T, result SteerResult) (SteerOutcome, error) {
	remaining := slices.Delete(slices.Clone(s.queue), idx, idx+1)
	if result == SteerJoined {
		// The Agent already consumed this item. Keep it out of the worker
		// even if checkpointing this irreversible delivery needs a retry.
		if s.cfg.RecordJoined != nil {
			s.persistMu.Lock()
			s.cfg.RecordJoined(item)
			s.persistMu.Unlock()
		}
		s.queue = remaining
		return SteerOutcomeJoined, nil
	}
	if err := s.orderLocked(append([]T{item}, remaining...)); err != nil {
		return SteerOutcomeUnset, err
	}
	if result != SteerDeclined {
		return SteerOutcomeNext, nil
	}
	if s.hasActive {
		if s.steerMarks == nil {
			s.steerMarks = map[string]SteerMark{}
		}
		s.steerMarks[id] = SteerMarkQueued
	}
	return SteerOutcomeQueued, nil
}

func (s *Session[T]) indexLocked(id string) int {
	for i, it := range s.queue {
		if s.cfg.View(it).ID == id {
			return i
		}
	}
	return -1
}
