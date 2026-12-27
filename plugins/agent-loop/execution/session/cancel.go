package session

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"github.com/google/uuid"

	apperr "github.com/cocofhu/grasp/kernel/errors"
	conversationopsapi "github.com/cocofhu/grasp/plugins/agent-loop/execution/api"
	conversationcodes "github.com/cocofhu/grasp/plugins/conversation/api/errcodes"
	turnqueue "github.com/cocofhu/grasp/plugins/conversation/queue"
	conversationapi "github.com/cocofhu/grasp/plugins/conversation/records/api"
)

// Cancel checks current access even on replay. The control binds to the
// server-assigned turn, never to the head at the time of a retry.
func (s *Service) Cancel(ctx context.Context, id, user string, input conversationopsapi.CancelInput) (conversationopsapi.CancelResult, error) {
	result := conversationopsapi.CancelResult{CancelInput: input}
	if _, err := s.requireWritable(id, user); err != nil {
		return result, err
	}
	if err := s.authorize(ctx, user); err != nil {
		return result, err
	}
	control, err := uuid.Parse(input.ControlID)
	if err != nil || control == uuid.Nil || control.String() != input.ControlID ||
		input.TurnID == "" || len(input.TurnID) > 191 ||
		strings.TrimSpace(input.TurnID) != input.TurnID || strings.ContainsRune(input.TurnID, 0) {
		return result, apperr.New(http.StatusBadRequest, apperr.RequestInvalid, "turnId and a controlId UUID are required", nil)
	}
	state, err := s.runtime.PendingStore().CancelTurn(ctx, id, input.TurnID, input.ControlID, func() (turnqueue.CancelTarget, error) {
		return s.cancelTarget(ctx, id, input.TurnID)
	})
	switch {
	case errors.Is(err, turnqueue.ErrQueueReplaced), errors.Is(err, turnqueue.ErrClaimMissing):
		return result, apperr.Wrap(err, http.StatusServiceUnavailable, conversationcodes.SessionRecovering, "turn ownership changed", nil)
	case err != nil:
		return result, err
	case state == conversationapi.TurnQueued:
		return result, apperr.New(http.StatusConflict, apperr.RequestConflict, "turn is waiting", nil)
	case state == conversationapi.TurnAbsent:
		return result, apperr.New(http.StatusNotFound, conversationcodes.TurnNotFound, "turn not found", nil)
	}
	result.OK, result.State = true, state
	return result, nil
}

func (s *Service) cancelTarget(ctx context.Context, id, turn string) (turnqueue.CancelTarget, error) {
	// Read the FIFO before the transcript so a concurrent completion wins.
	pending, err := s.runtime.PendingStore().StartedByID(ctx, id, []string{turn})
	if err != nil {
		return turnqueue.CancelTarget{}, err
	}
	states, err := s.SavedTurnStates(ctx, id, []string{turn})
	if err != nil {
		return turnqueue.CancelTarget{}, err
	}
	state := states[turn]
	switch state {
	case conversationapi.TurnSucceeded, conversationapi.TurnFailed, conversationapi.TurnStopped:
		return turnqueue.CancelTarget{State: state}, nil
	default:
	}
	active, found := pending[turn]
	if !found {
		if state == conversationapi.TurnRecorded {
			return turnqueue.CancelTarget{}, turnqueue.ErrQueueReplaced
		}
		return turnqueue.CancelTarget{State: conversationapi.TurnAbsent}, nil
	}
	if !active {
		return turnqueue.CancelTarget{State: conversationapi.TurnQueued}, nil
	}
	return s.runtime.ActiveCancelTarget(ctx, id, turn)
}
