package session

import (
	"context"

	conversationopsapi "github.com/cocofhu/grasp/plugins/agent-loop/execution/api"
	turnqueue "github.com/cocofhu/grasp/plugins/conversation/queue"
	"github.com/cocofhu/grasp/plugins/sandbox/gateway"
	"github.com/cocofhu/grasp/plugins/sandbox/runtime"
	"github.com/cocofhu/grasp/plugins/storage/blob"
)

// SubmitSteer handles an inline steer. The standalone queue action still
// addresses a particular waiter and has no client request ID of its own.
func (s *Service) SubmitSteer(ctx context.Context, id, user string, input conversationopsapi.TurnInput) (turnqueue.SteerOutcome, error) {
	input.Steer = true
	ack, replay, err := s.admitTurn(id, user, input)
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

// turnSteerer is a chat backend that can add input to a sandbox's running
// turn. Backends without it steer by interrupting.
type turnSteerer interface {
	Steer(ctx context.Context, id uint, text string, images []blob.PromptImage) (gateway.SteerStatus, error)
}

func (s *Service) steerSandboxTurn(ctx context.Context, sessionID string, id uint, text string, images []blob.PromptImage, claim func() bool) turnqueue.SteerResult {
	st, _ := s.chat.(turnSteerer)
	if s.env != nil && s.chat == nil {
		client := s.env.SessionClient(sessionID)
		if client == nil {
			return turnqueue.SteerDeferred
		}
		st = sessionSteerer{client}
	}
	if st == nil || id == 0 {
		return turnqueue.SteerRejected
	}
	if claim != nil && !claim() {
		return turnqueue.SteerDeferred
	}
	status, err := st.Steer(ctx, id, text, images)
	if err != nil && ctx.Err() != nil {
		return turnqueue.SteerUnconfirmed
	}
	return runtime.SteerResult(status, err)
}
