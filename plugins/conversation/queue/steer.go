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

var ErrSteerUnconfirmed = errors.New("steer delivery not confirmed")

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
	// SteerUnconfirmed: the bridge may have accepted the input. Keep it
	// out of the executable FIFO even when the caller is still connected.
	SteerUnconfirmed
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
// of its own while it is being delivered into the current one. A caller
// disconnect must not hand an unacknowledged delivery back to the queue.
// The owner poller calls steer directly with its own shutdown context.
// An optional guard rechecks the addressed activation under the gate.
func (s *Session[T]) Steer(ctx context.Context, id string, guard func(T, bool) error) (SteerOutcome, error) {
	return s.steer(context.WithoutCancel(ctx), id, guard)
}

func (s *Session[T]) steer(ctx context.Context, id string, guard func(T, bool) error) (SteerOutcome, error) {
	id = strings.TrimSpace(id)
	if id == "" {
		return SteerOutcomeUnset, ErrItemIDRequired
	}
	if frame := s.markSteerPending(id); frame != nil {
		s.publish(*frame)
	}
	outcome, frame, err := s.steerGated(ctx, id, guard)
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
func (s *Session[T]) steerGated(ctx context.Context, id string, guard func(T, bool) error) (SteerOutcome, *sessionFrame, error) {
	if err := s.transitionMu.lockContext(ctx); err != nil {
		return SteerOutcomeUnset, nil, err
	}
	defer s.transitionMu.Unlock()

	s.mu.Lock()
	if guard != nil {
		if err := guard(s.active, s.hasActive); err != nil {
			s.mu.Unlock()
			return SteerOutcomeUnset, nil, err
		}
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
	deliverCtx, stop := context.WithCancel(ctx)
	defer stop()
	s.steerStop = stop
	s.mu.Unlock()

	delivery := steerDelivery{result: SteerRejected}
	if hasActive && s.cfg.SteerTurn != nil {
		if turn != nil {
			grace := steerTurnEndGrace
			defer context.AfterFunc(turn, func() { time.AfterFunc(grace, stop) })()
		}
		claim := func(marked T) bool {
			if delivery.claimErr = ctx.Err(); delivery.claimErr != nil {
				return false
			}
			delivery.claimErr = s.claimSteer(id, marked)
			delivery.claimed = delivery.claimErr == nil
			return delivery.claimed
		}
		if err := guardTurn(func() { delivery.result = s.cfg.SteerTurn(deliverCtx, active, item, claim) }); err != nil {
			delivery.result = SteerRejected
		}
	}

	delivery.cancelled = deliverCtx.Err() != nil
	delivery.shutdownErr = ctx.Err()
	return s.finishSteer(id, item, delivery)
}

type steerDelivery struct {
	result      SteerResult
	claimed     bool
	claimErr    error
	cancelled   bool
	shutdownErr error
}

func (s *Session[T]) finishSteer(id string, item T, delivery steerDelivery) (SteerOutcome, *sessionFrame, error) {
	result := delivery.result
	s.mu.Lock()
	s.steerStop = nil
	s.steerClaimID = ""
	if delivery.claimErr != nil {
		s.mu.Unlock()
		return SteerOutcomeUnset, nil, delivery.claimErr
	}
	if result == SteerUnconfirmed {
		// A disconnect can interrupt delivery after its intent was saved.
		// Leave the durable marker for recovery. As on a crash, never run that
		// input again or report it as joined without an acknowledgement.
		if idx := s.indexLocked(id); delivery.claimed && idx >= 0 {
			s.queue = slices.Delete(s.queue, idx, idx+1)
		}
		delete(s.steerMarks, id)
		frame := s.queueFrameLocked(s.hasActive)
		s.mu.Unlock()
		return SteerOutcomeUnset, &frame, errors.Join(ErrSteerUnconfirmed, delivery.shutdownErr)
	}
	if result != SteerJoined && delivery.cancelled {
		result = SteerDeferred
	}
	delete(s.steerMarks, id)
	// Remove does not take the gate; the item may have left meanwhile.
	idx := s.indexLocked(id)
	if idx < 0 {
		frame := s.queueFrameLocked(s.hasActive)
		s.mu.Unlock()
		if result == SteerJoined {
			return SteerOutcomeJoined, &frame, nil
		}
		return SteerOutcomeUnset, &frame, ErrNotFound
	}
	if delivery.claimed {
		// A handback restores the original value even if moving it to the
		// front fails. The pump persists its start before it can execute.
		s.queue[idx] = item
	}
	outcome, err := s.applySteerLocked(id, idx, item, result)
	interrupt := err == nil && s.hasActive && result == SteerRejected
	var cancelFn context.CancelCauseFunc
	if interrupt {
		s.cancelRequested = true
		cancelFn = s.cancelFn
	}
	frame := s.queueFrameLocked(s.hasActive)
	state := s.persistStateLocked()
	s.mu.Unlock()

	if result == SteerJoined || (delivery.claimed && err != nil) {
		// A failed promotion leaves the old order in place. Retry just the
		// release so a known handback survives a transient write failure.
		s.finishPersist(state)
	}
	if interrupt {
		if cancelFn != nil {
			cancelFn(nil)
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
	if s.hasActive && s.cfg.SteerHandback != nil {
		item = s.cfg.SteerHandback(s.active, item, result == SteerDeclined)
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
