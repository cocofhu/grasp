package session

import (
	"context"
	"encoding/json"

	"github.com/rs/zerolog/log"

	apperr "github.com/cocofhu/grasp/kernel/errors"
	"github.com/cocofhu/grasp/plugins/agent-loop/internal/acpchunk"
	"github.com/cocofhu/grasp/plugins/sandbox/gateway"
)

// Restore the two projections from the same confirmed envelopes. Replaying
// them locally neither republishes them nor sends input to the worker.
func (c *conversationChat) resumeStream(ctx context.Context, q *conversationTurn) (context.Context, error) {
	turn := q.ID
	after, prefix, err := c.stream.TurnPrefix(context.WithoutCancel(ctx), turn)
	if err != nil {
		return ctx, err
	}
	c.mu.Lock()
	c.reply = gateway.Reply{}
	c.events = acpchunk.EventLog{}
	for _, raw := range prefix {
		c.reply.Add(raw)
		c.events.Add(raw)
	}
	c.mu.Unlock()
	for _, raw := range prefix {
		c.confirmSteer(raw, turn)
	}
	return c.turnStream(ctx, q, after, prefix), nil
}

func (c *conversationChat) turnStream(ctx context.Context, q *conversationTurn, after int, prefix []json.RawMessage) context.Context {
	turn := q.ID
	ctx = gateway.WithTurnReady(ctx, func(supportsSteer bool) {
		c.setPhase(ConversationPhaseRunning, supportsSteer && !q.Command.ChangesContext())
	})
	return gateway.WithTurnStream(ctx, after, prefix, func(raw json.RawMessage, position int) (json.RawMessage, bool) {
		return c.stream.CommitDelta(turn, raw, position)
	})
}

// The managed reader calls this only after contiguous publication.
func (c *conversationChat) onAcp(raw json.RawMessage) {
	c.mu.Lock()
	c.reply.Add(raw)
	c.events.Add(raw)
	target := c.turnID
	c.mu.Unlock()
	c.confirmSteer(raw, target)
	// In-process backends do not participate in the worker protocol.
	var envelope struct {
		TurnSeq int `json:"turnSeq"`
	}
	if json.Unmarshal(raw, &envelope) == nil && envelope.TurnSeq == 0 {
		c.stream.Acp(raw)
	}
}

func (c *conversationChat) confirmSteer(raw json.RawMessage, target string) {
	if item := gateway.DeliveredSteer(raw, target); item != "" {
		if err := c.svc.runtime.PendingStore().ConfirmSteer(c.id, item); err != nil {
			log.Warn().Err(err).Str("session_ref", apperr.DiagnosticRef(c.id)).Msg("conversation: record steer delivery")
		}
	}
}
