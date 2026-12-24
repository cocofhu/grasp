package conversationops

import (
	"context"
	"errors"
	"net/http"

	apperr "github.com/cocofhu/grasp/kernel/errors"
	conversationcodes "github.com/cocofhu/grasp/plugins/conversation/api/errcodes"
	turnqueue "github.com/cocofhu/grasp/plugins/conversation/queue"
)

// QueueActions edits a session's current worker when it exists.
type QueueActions struct {
	EditWaiting  func(context.Context, string, turnqueue.EditAction, []string) (bool, error)
	RequireOwner func(id, user string) error
	Lookup       func(id string) *turnqueue.Session[*Turn]
	Pending      *turnqueue.PendingStore
	CancelTurns  func(id string) error
}

// Cancel stops the active turn and drops queued ones, including deferred turns.
func (q QueueActions) Cancel(id, user string) error {
	if err := q.RequireOwner(id, user); err != nil {
		return err
	}
	return q.CancelTurns(id)
}

// A subscription may have created an empty local queue. Only a worker with
// live items can edit them directly. Otherwise address the durable activation.
func (q QueueActions) edit(ctx context.Context, id, user string, action turnqueue.EditAction, ids []string, claim *turnqueue.SteerAdmission) (turnqueue.SteerOutcome, error) {
	if err := q.RequireOwner(id, user); err != nil {
		return turnqueue.SteerOutcomeUnset, err
	}
	var out turnqueue.SteerOutcome
	var err error
	queue := q.Lookup(id)
	if queue != nil {
		if err := queue.RefreshWaiting(); err != nil {
			return out, err
		}
	}
	forward := queue == nil || queue.Ready()
	if !forward {
		switch action {
		case turnqueue.EditRemove:
			// Preserve the live queue's conflict response for a repeated removal.
			err = queue.Remove(ids[0])
			if !errors.Is(err, turnqueue.ErrQueueReplaced) {
				return out, err
			}
		case turnqueue.EditReorder:
			err = queue.Reorder(ids)
		case turnqueue.EditSteer:
			out, err = queue.Steer(ctx, ids[0], steerGuard(claim))
			forward = errors.Is(err, turnqueue.ErrNotFound)
		}
		if errors.Is(err, turnqueue.ErrQueueReplaced) {
			forward, err = true, nil
		}
	}
	if forward {
		var handled bool
		if action != turnqueue.EditSteer && q.EditWaiting != nil {
			handled, err = q.EditWaiting(ctx, id, action, ids)
		}
		if err == nil && !handled {
			out, err = q.Pending.ForwardEdit(ctx, id, action, ids, claim)
		}
	}
	switch {
	case errors.Is(err, turnqueue.ErrSteerUnconfirmed):
		return turnqueue.SteerOutcomeUnset, apperr.Wrap(err, http.StatusConflict, conversationcodes.SteerDeliveryUnknown, "steer delivery could not be confirmed", nil)
	case errors.Is(err, turnqueue.ErrItemActive):
		return turnqueue.SteerOutcomeNext, nil
	case errors.Is(err, turnqueue.ErrNotFound) && action != turnqueue.EditReorder:
		return turnqueue.SteerOutcomeUnset, queuedTurnNotFound()
	case errors.Is(err, turnqueue.ErrQueueReplaced), errors.Is(err, turnqueue.ErrItemCountMismatch):
		return turnqueue.SteerOutcomeUnset, apperr.Wrap(err, http.StatusConflict, apperr.RequestConflict, "queue edit could not be confirmed", nil)
	}
	return out, err
}

func (q QueueActions) Reorder(id, user string, ids []string) error {
	_, err := q.edit(context.Background(), id, user, turnqueue.EditReorder, ids, nil)
	return err
}

func (q QueueActions) Remove(id, user, turnID string) error {
	_, err := q.edit(context.Background(), id, user, turnqueue.EditRemove, []string{turnID}, nil)
	return err
}

func (q QueueActions) Steer(ctx context.Context, id, user, turnID string, claim *turnqueue.SteerAdmission) (turnqueue.SteerOutcome, error) {
	return q.edit(ctx, id, user, turnqueue.EditSteer, []string{turnID}, claim)
}

// Only a standalone action can choose the current activation. An empty
// admission claim means there was no active turn when the input arrived.
func steerGuard(claim *turnqueue.SteerAdmission) func(*Turn, bool) error {
	if claim == nil {
		return nil
	}
	expected := claim.Claim
	hadActive := expected != ""
	return func(active *Turn, present bool) error {
		if present != hadActive || present && active.Claim != expected {
			return turnqueue.ErrQueueReplaced
		}
		return nil
	}
}

func queuedTurnNotFound() error {
	return apperr.New(http.StatusNotFound, conversationcodes.TurnNotFound, "queued message not found", nil)
}
