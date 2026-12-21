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
	Pending       *turnqueue.PendingStore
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

// A subscription may have created an empty local queue. Only a worker with
// live items can edit them directly. Otherwise address the durable activation.
func (q QueueActions) edit(ctx context.Context, id, user string, action turnqueue.EditAction, ids []string) (turnqueue.SteerOutcome, error) {
	if err := q.RequireOwner(id, user); err != nil {
		return turnqueue.SteerOutcomeUnset, err
	}
	var out turnqueue.SteerOutcome
	var err error
	if queue := q.Lookup(id); queue != nil && !queue.Ready() {
		switch action {
		case turnqueue.EditRemove:
			// Preserve the live queue's conflict response for a repeated removal.
			return turnqueue.SteerOutcomeUnset, queue.Remove(ids[0])
		case turnqueue.EditReorder:
			err = queue.Reorder(ids)
		case turnqueue.EditSteer:
			out, err = queue.Steer(ctx, ids[0])
			if errors.Is(err, turnqueue.ErrNotFound) {
				out, err = q.Pending.ForwardEdit(ctx, id, action, ids)
			}
		}
	} else {
		out, err = q.Pending.ForwardEdit(ctx, id, action, ids)
	}
	switch {
	case errors.Is(err, turnqueue.ErrSteerUnconfirmed):
		return turnqueue.SteerOutcomeUnset, apperr.Wrap(err, http.StatusConflict, apperr.SteerDeliveryUnknown, "steer delivery could not be confirmed", nil)
	case errors.Is(err, turnqueue.ErrItemActive):
		return turnqueue.SteerOutcomeNext, nil
	case errors.Is(err, turnqueue.ErrNotFound) && action != turnqueue.EditReorder:
		return turnqueue.SteerOutcomeUnset, queuedTurnNotFound()
	case errors.Is(err, turnqueue.ErrQueueReplaced), errors.Is(err, turnqueue.ErrItemCountMismatch):
		return turnqueue.SteerOutcomeUnset, apperr.New(http.StatusConflict, apperr.RequestConflict, "queue edit could not be confirmed", nil)
	}
	return out, err
}

func (q QueueActions) Reorder(id, user string, ids []string) error {
	_, err := q.edit(context.Background(), id, user, turnqueue.EditReorder, ids)
	return err
}

func (q QueueActions) Remove(id, user, turnID string) error {
	_, err := q.edit(context.Background(), id, user, turnqueue.EditRemove, []string{turnID})
	return err
}

func (q QueueActions) Steer(ctx context.Context, id, user, turnID string) (turnqueue.SteerOutcome, error) {
	return q.edit(ctx, id, user, turnqueue.EditSteer, []string{turnID})
}

func queuedTurnNotFound() error {
	return apperr.New(http.StatusNotFound, apperr.TurnNotFound, "queued message not found", nil)
}
