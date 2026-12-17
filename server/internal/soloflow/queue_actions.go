package soloflow

import (
	"context"
	"errors"
	"net/http"

	"github.com/cocofhu/grasp/internal/apperr"
	"github.com/cocofhu/grasp/internal/chatsession"
)

// QueueActions edits a session's current worker when it exists.
type QueueActions struct {
	RequireOwner  func(id, user string) error
	Lookup        func(id string) *chatsession.Session[*Turn]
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
		return queue.Reorder(ids)
	}
	return nil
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
func (q QueueActions) Steer(ctx context.Context, id, user, turnID string) (chatsession.SteerOutcome, error) {
	if err := q.RequireOwner(id, user); err != nil {
		return chatsession.SteerOutcomeUnset, err
	}
	return SteerPending(ctx, q.Lookup(id), turnID)
}

// SteerPending steers a previously authorized turn in the existing queue.
func SteerPending(ctx context.Context, queue *chatsession.Session[*Turn], turnID string) (chatsession.SteerOutcome, error) {
	if queue == nil {
		return chatsession.SteerOutcomeUnset, queuedTurnNotFound()
	}
	out, err := queue.Steer(ctx, turnID)
	switch {
	case errors.Is(err, chatsession.ErrItemActive):
		// It started on its own meanwhile; that is what steering asked for.
		return chatsession.SteerOutcomeNext, nil
	case errors.Is(err, chatsession.ErrNotFound):
		return chatsession.SteerOutcomeUnset, queuedTurnNotFound()
	}
	return out, err
}

func queuedTurnNotFound() error {
	return apperr.New(http.StatusNotFound, apperr.TurnNotFound, "queued message not found", nil)
}
