package session

import (
	"context"

	conversationopsapi "github.com/cocofhu/grasp/plugins/agent-loop/execution/api"
	turnqueue "github.com/cocofhu/grasp/plugins/conversation/queue"
	"github.com/cocofhu/grasp/plugins/sandbox/runtime"
	"github.com/cocofhu/grasp/plugins/storage/blob"
)

// SubmitSteer handles an inline steer. The standalone queue action still
// addresses a particular waiter and has no client request ID of its own.
func (s *Service) SubmitSteer(ctx context.Context, id, user string, input conversationopsapi.TurnInput) (turnqueue.SteerOutcome, error) {
	input.Steer = true
	ack, replay, err := s.admitTurn(id, user, input)
	recordAdmission(ctx, ack.UserMsgID, replay, err)
	if err != nil {
		return turnqueue.SteerOutcomeUnset, err
	}
	pending := s.runtime.PendingStore()
	if replay {
		return pending.WaitSteerReceipt(ctx, id, input.ClientMessageID, ack.UserMsgID)
	}
	result, err := s.queueActions().Steer(ctx, id, user, ack.UserMsgID, &turnqueue.SteerAdmission{Claim: ack.claim, RequestID: input.ClientMessageID})
	return pending.SettleSteer(ctx, id, input.ClientMessageID, ack.UserMsgID, result, err)
}

func (s *Service) steerSandboxTurn(ctx context.Context, sessionID string, id uint, text string, images []blob.PromptImage, claim func() bool) turnqueue.SteerResult {
	if s.backend == nil || id == 0 {
		return turnqueue.SteerRejected
	}
	return s.backend.Steer(ctx, sessionID, id, text, images, claim)
}

func (s projectBackend) Steer(ctx context.Context, sessionID string, _ uint, text string, images []blob.PromptImage, claim func() bool) turnqueue.SteerResult {
	client := s.env.SessionClient(sessionID)
	if client == nil || !client.IsConnected() || client.InFlightOpID() == "" {
		return turnqueue.SteerDeferred
	}
	if claim != nil && !claim() {
		return turnqueue.SteerDeferred
	}
	status, err := client.Steer(ctx, text, images)
	if err != nil && ctx.Err() != nil {
		return turnqueue.SteerUnconfirmed
	}
	return runtime.SteerResult(status, err)
}
