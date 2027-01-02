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
	var disconnected time.Time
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
		if observationExpired(&disconnected) {
			return messageapi.ErrExecutionLost
		}
		log.Ctx(ctx).Warn().Str("turn_id", q.ID).Int64("retry_ms", delay.Milliseconds()).Msg("retrying final receipt")
		time.Sleep(delay)
	}
}

func (c *conversationChat) deliverReceipt(ctx context.Context, q *conversationTurn, receipt *finalReceipt) (resultErr error) {
	s := c.svc
	store := s.runtime.PendingStore()
	epoch, err := store.ActiveEpoch(ctx, c.id, q.ID, q.Claim)
	// An attempt can end before ConfirmTurn, including loss of the claim
	// during a retry. Only label success after an explicit completion.
	var outcome string
	defer func() {
		if resultErr != nil || outcome != "" {
			recordDelivery(ctx, q.ID, "confirm", outcome, epoch, resultErr)
		}
	}()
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
		outcome = "session_closed"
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
	identity := gateway.WithTurnOrigin(gateway.WithExecution(ctx, q.ID, epoch), q.WorkerChatID, q.RuntimeBinding, q.WorkerGeneration)
	err = s.env.ConfirmTurn(gateway.WithDispatchCheck(identity, check), conversationrecords.BindingFor(row), agent, receipt.reply, receipt.position)
	if errors.Is(err, gateway.ErrWorkerLost) {
		// The answer and usage are durable. There is no longer an original
		// payload to release. Only the current owner may retire this head.
		err = check()
		outcome = "worker_retired"
		return err
	}
	outcome = "released"
	return err
}

// Start the clock on failure, never on dispatch. A long-running connected
// operation has no recovery deadline. Expiry yields only the local lease,
// without an Agent cancel, a terminal event or a change to the durable FIFO.
func observationExpired(since *time.Time) bool {
	if since.IsZero() {
		*since = time.Now()
		return false
	}
	return time.Since(*since) >= turnqueue.ObservationWindow
}
