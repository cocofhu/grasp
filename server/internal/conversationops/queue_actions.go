package conversationops

import (
	"context"
	"errors"
	"net/http"

	"github.com/cocofhu/grasp/internal/apperr"
	"github.com/cocofhu/grasp/internal/turnqueue"
)

// QueueActions edits a session's current worker when it exists.
type QueueActions struct {
	RequireOwner  func(id, user string) error
	Lookup        func(id string) *turnqueue.Session[*Turn]
	HasPending    func(id string) (bool, error)
	ClearDeferred func(id string) error
}

// Cancel stops the active turn and drops queued ones, including deferred turns.
func (q QueueActions) Cancel(id, user string) error {
	if err := q.RequireOwner(id, user); err != nil {
		return err
	}
	// Check deferred work before looking up the worker. A restore completing
	// during cancellation can otherwise escape both checks.
	if err := q.ClearDeferred(id); err != nil {
		return err
	}
	if queue := q.Lookup(id); queue != nil {
		if err := queue.CancelChecked(true); err != nil {
			return err
		}
	}
	return nil
}

// CancelPreview only cancels when the requested turn is still active.
func (q QueueActions) CancelPreview(id, user, turnID string) error {
	if err := q.RequireOwner(id, user); err != nil {
		return err
	}
	if queue := q.Lookup(id); queue != nil {
		if cancelled, err := queue.CancelActiveChecked(turnID, true); cancelled || err != nil {
			return err
		}
	}
	return apperr.New(http.StatusConflict, apperr.TurnChanged, "the current reply has changed; retry", nil)
}

// Reorder applies a new order to matching pending turns.
func (q QueueActions) Reorder(id, user string, ids []string) error {
	if err := q.RequireOwner(id, user); err != nil {
		return err
	}
	if queue := q.Lookup(id); queue != nil {
		err := queue.Reorder(ids)
		if !errors.Is(err, turnqueue.ErrItemCountMismatch) && !errors.Is(err, turnqueue.ErrQueueReplaced) {
			return err
		}
	} else if len(ids) == 0 {
		// An empty order is a no-op only for a genuinely empty cold queue.
		if pending, err := q.HasPending(id); err != nil || !pending {
			return err
		}
	}
	// A peer can read the durable queue, but only the worker that commits
	// the new order may acknowledge it.
	return apperr.New(http.StatusConflict, apperr.RequestConflict, "queue order could not be applied", nil)
}

// Remove drops a turn that is still waiting.
func (q QueueActions) Remove(id, user, turnID string) error {
	if err := q.RequireOwner(id, user); err != nil {
		return err
	}
	if queue := q.Lookup(id); queue != nil {
		return queue.Remove(turnID)
	}
	return queuedTurnNotFound()
}

// Steer tries to deliver the pending turn to the running agent.
func (q QueueActions) Steer(ctx context.Context, id, user, turnID string) (turnqueue.SteerOutcome, error) {
	if err := q.RequireOwner(id, user); err != nil {
		return turnqueue.SteerOutcomeUnset, err
	}
	queue := q.Lookup(id)
	if queue == nil {
		return turnqueue.SteerOutcomeUnset, queuedTurnNotFound()
	}
	out, err := queue.Steer(ctx, turnID)
	switch {
	case errors.Is(err, turnqueue.ErrItemActive):
		// It started on its own meanwhile; that is what steering asked for.
		return turnqueue.SteerOutcomeNext, nil
	case errors.Is(err, turnqueue.ErrNotFound):
		return turnqueue.SteerOutcomeUnset, queuedTurnNotFound()
	}
	return out, err
}

func queuedTurnNotFound() error {
	return apperr.New(http.StatusNotFound, apperr.TurnNotFound, "queued message not found", nil)
}
