package session

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"time"

	"github.com/rs/zerolog/log"

	conversationops "github.com/cocofhu/grasp/plugins/agent-loop/execution"
	turnqueue "github.com/cocofhu/grasp/plugins/conversation/queue"
	messageapi "github.com/cocofhu/grasp/plugins/conversation/records/api/message"
	conversationturn "github.com/cocofhu/grasp/plugins/conversation/records/api/turn"
	"github.com/cocofhu/grasp/plugins/sandbox/gateway"
)

// One reader owns the ordered ACP updates. A replacement loads the delivered
// calls before replay, even if the worker has already trimmed its event log.
type actionReader struct {
	chat  *conversationChat
	store *turnqueue.PendingStore
	head  *conversationTurn
	op    string
	calls []turnqueue.ActionEvidence
	seen  map[string]bool
	lost  bool
}

func (c *conversationChat) actions(ctx context.Context, resume bool) *actionReader {
	head, active := c.sess.Active()
	id, _ := gateway.ExecutionIdentity(ctx)
	if !active || id == "" || head.ID != id {
		return nil
	}
	a := &actionReader{chat: c, store: c.svc.runtime.PendingStore(), head: head, op: gateway.TurnOperation(id), seen: make(map[string]bool)}
	if resume {
		a.persist(ctx, func(ctx context.Context) error {
			var err error
			a.calls, err = a.store.ActionEvidenceFor(ctx, c.id, head.ID, head.Claim)
			return err
		})
	}
	return a
}

// Never convert a storage outage into permission to advance. Retry only the
// fenced evidence read/write. The queue heartbeat retires a superseded reader.
func (a *actionReader) persist(ctx context.Context, fn func(context.Context) error) {
	for delay := 50 * time.Millisecond; ; delay = min(2*time.Second, 2*delay) {
		err := fn(context.WithoutCancel(ctx))
		if err == nil {
			return
		}
		if retiredWorker(err) || errors.Is(context.Cause(ctx), messageapi.ErrExecutionLost) {
			a.lost = true
			return
		}
		log.Warn().Err(err).Str("session", a.chat.id).Msg("retrying tool evidence checkpoint")
		time.Sleep(delay)
	}
}

func (a *actionReader) save(ctx context.Context) {
	a.persist(ctx, func(ctx context.Context) error {
		return a.store.CheckpointActions(ctx, a.chat.id, a.head.ID, a.head.Claim, a.calls)
	})
}

func (a *actionReader) observe(ctx context.Context, raw json.RawMessage) {
	call, receipt := gateway.ActionFrame(raw, a.op)
	i := slices.IndexFunc(a.calls, func(c turnqueue.ActionEvidence) bool { return c.CallID == call.CallID })
	if i < 0 && call.Kind == conversationturn.ActionNone {
		a.chat.onAcp(raw)
		return
	}
	if i < 0 {
		a.calls = append(a.calls, turnqueue.ActionEvidence{Action: call})
		i = len(a.calls) - 1
		a.save(ctx)
	}
	if receipt != nil && len(a.calls[i].Receipt) == 0 {
		a.calls[i].Receipt = receipt
		a.save(ctx)
	}
	if a.lost {
		return
	}
	if call.Kind != conversationturn.ActionNone {
		a.chat.onAcp(gateway.ActionStart(a.op, call.CallID))
	} else if receipt != nil && !a.seen[call.CallID] {
		a.seen[call.CallID] = true
		a.chat.onAcp(a.calls[i].Receipt)
	}
}

func (a *actionReader) lookup(ctx context.Context, prep conversationTurnPrep) map[string]json.RawMessage {
	ids := map[string]bool{}
	for _, call := range a.calls {
		if len(call.Receipt) == 0 {
			ids[call.CallID] = true
		}
	}
	if len(ids) == 0 || a.chat.svc.sbx == nil {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	sb, err := a.chat.svc.sbx.AttachResident(ctx, prep.sandboxID)
	if err != nil || sb == nil {
		return nil
	}
	results, err := sb.ACP().WithChatID(prep.row.ChatID).ActionReceipts(ctx, ids)
	if err != nil {
		log.Warn().Str("session", a.chat.id).Msg("external action receipts unavailable")
	}
	return results
}

func (a *actionReader) reconcile(ctx context.Context, prep conversationTurnPrep, out *conversationops.TurnOutput) {
	if a == nil || a.lost || len(a.calls) == 0 || retryObservation(out.Err) || errors.Is(context.Cause(ctx), messageapi.ErrExecutionLost) {
		return
	}
	results := a.lookup(ctx, prep)
	for i, call := range a.calls {
		if a.seen[call.CallID] {
			continue
		}
		if receipt := results[call.CallID]; receipt != nil && len(call.Receipt) == 0 {
			call.Receipt = receipt
			a.calls[i] = call
			a.save(ctx)
		}
		if len(call.Receipt) > 0 {
			out.Events = append(out.Events, call.Receipt)
		}
	}
}
