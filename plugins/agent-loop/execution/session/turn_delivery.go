package session

import (
	"context"
	"errors"
	"time"

	"github.com/rs/zerolog/log"

	turnqueue "github.com/cocofhu/grasp/plugins/conversation/queue"
	messageapi "github.com/cocofhu/grasp/plugins/conversation/records/api/message"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/sessionstate"
	conversationrecords "github.com/cocofhu/grasp/plugins/conversation/records/api/storage"
	"github.com/cocofhu/grasp/plugins/sandbox/gateway"
)

// Cache only the immutable identity between attempts. Every send still
// requires a fresh ownership check, even after an earlier ACK was lost.
type finalReceipt struct {
	reply    string
	position int
}

func (s *Service) readFinalReceipt(ctx context.Context, id, turnID string) (finalReceipt, error) {
	reply, events, err := s.FinalReply(ctx, id, turnID)
	if err != nil || reply == "" {
		return finalReceipt{}, err
	}
	return finalReceipt{reply, gateway.FinalPosition(turnID, events)}, nil
}

func (s *Service) hasFinalReply(id, turnID string) (bool, error) {
	receipt, err := s.readFinalReceipt(context.Background(), id, turnID)
	return receipt.position > 0, err
}

// Keep the same fenced head until the worker has released its result.
// A replacement recovers through normal expired-head discovery, even when
// the previous controller died after committing but before sending the ACK.
func (c *conversationChat) confirmResult(ctx context.Context, q *conversationTurn) error {
	var receipt finalReceipt
	for delay := 200 * time.Millisecond; ; delay = min(5*time.Second, delay*2) {
		if errors.Is(context.Cause(ctx), messageapi.ErrExecutionLost) {
			return turnqueue.ErrQueueReplaced
		}
		attempt, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		err := c.deliverReceipt(attempt, q, &receipt)
		cancel()
		if err == nil || errors.Is(err, turnqueue.ErrQueueReplaced) {
			return err
		}
		log.Warn().Err(err).Str("session", c.id).Str("turn", q.ID).Dur("retry", delay).Msg("retrying final receipt")
		time.Sleep(delay)
	}
}

func (c *conversationChat) deliverReceipt(ctx context.Context, q *conversationTurn, receipt *finalReceipt) error {
	s := c.svc
	store := s.runtime.PendingStore()
	epoch, err := store.ActiveEpoch(ctx, c.id, q.ID, q.Claim)
	if err != nil {
		return err
	}
	row, err := s.LoadContext(ctx, c.id)
	if retiredWorker(err) {
		return turnqueue.ErrQueueReplaced
	}
	if err != nil {
		return err
	}
	// An explicit close releases the whole worker binding.
	if row.Status == sessionstate.Closing || row.Status == sessionstate.Closed {
		return nil
	}
	if receipt.position <= 0 {
		*receipt, err = s.readFinalReceipt(ctx, c.id, q.ID)
		if err != nil {
			return err
		}
		if receipt.position <= 0 {
			return gateway.ErrResumePending
		}
	}
	agent, err := s.selection.Agent(row)
	if err != nil {
		return err
	}
	check := func() error {
		current, err := store.ActiveEpoch(ctx, c.id, q.ID, q.Claim)
		if err == nil && current != epoch {
			return turnqueue.ErrQueueReplaced
		}
		return err
	}
	identity := gateway.WithWorkerGeneration(gateway.WithExecution(ctx, q.ID, epoch), q.WorkerGeneration)
	return s.env.ConfirmTurn(gateway.WithDispatchCheck(identity, check), conversationrecords.BindingFor(row), agent, receipt.reply, receipt.position)
}
