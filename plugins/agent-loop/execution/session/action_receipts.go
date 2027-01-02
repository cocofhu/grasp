package session

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"time"

	"github.com/rs/zerolog/log"

	apperr "github.com/cocofhu/grasp/kernel/errors"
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
	if !active || id == "" || head.ID != id || head.Command.ChangesContext() {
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
		log.Warn().Err(err).Str("session_ref", apperr.DiagnosticRef(a.chat.id)).Msg("retrying tool evidence checkpoint")
		time.Sleep(delay)
	}
}

func (a *actionReader) save(ctx context.Context) {
	a.persist(ctx, func(ctx context.Context) error {
		return a.store.CheckpointActions(ctx, a.chat.id, a.head.ID, a.head.Claim, a.calls)
	})
}

// Apply the first dispatch and first business receipt independently for each
// call. A failed write leaves the reader unchanged so publication can retry.
func (a *actionReader) record(ctx context.Context, call conversationturn.Action, receipt json.RawMessage) (*turnqueue.ActionEvidence, error) {
	if call.CallID == "" {
		return nil, nil
	}
	i := slices.IndexFunc(a.calls, func(c turnqueue.ActionEvidence) bool { return c.CallID == call.CallID })
	var next []turnqueue.ActionEvidence
	switch {
	case i < 0 && call.Kind == conversationturn.ActionNone:
		return nil, nil
	case i < 0:
		i = len(a.calls)
		next = append(slices.Clone(a.calls), turnqueue.ActionEvidence{Action: call})
	case receipt != nil && len(a.calls[i].Receipt) == 0:
		next = slices.Clone(a.calls)
		next[i].Receipt = receipt
	default:
		return &a.calls[i], nil
	}
	if err := a.store.CheckpointActions(ctx, a.chat.id, a.head.ID, a.head.Claim, next); err != nil {
		return nil, err
	}
	a.calls = next
	return &a.calls[i], nil
}

// The journal and transcript are driven by the same ordered reader. Either
// can encounter a call first. Only the transcript tracks which receipts it
// already contains, including the confirmed prefix restored on takeover.
func (a *actionReader) prepare(ctx context.Context, raw json.RawMessage) (json.RawMessage, error) {
	return a.project(ctx, raw, false)
}

func (a *actionReader) project(ctx context.Context, raw json.RawMessage, transcript bool) (json.RawMessage, error) {
	call, receipt := gateway.ActionFrame(raw, a.op)
	evidence, err := a.record(ctx, call, receipt)
	if err != nil || evidence == nil {
		return raw, err
	}
	if receipt == nil {
		if call.Kind == conversationturn.ActionNone {
			if transcript {
				return nil, nil
			}
			// A bare exit after dispatch is not another start or a result.
			return gateway.ActionReceiptAt(a.op, nil, raw), nil
		}
		return gateway.ActionStart(a.op, evidence.Action, raw), nil
	}
	if !transcript {
		return gateway.ActionReceiptAt(a.op, evidence.Receipt, raw), nil
	}
	if a.seen[call.CallID] {
		return nil, nil
	}
	a.seen[call.CallID] = true
	return evidence.Receipt, nil
}

func (a *actionReader) observe(ctx context.Context, raw json.RawMessage) {
	var projected json.RawMessage
	a.persist(ctx, func(ctx context.Context) error {
		var err error
		projected, err = a.project(ctx, raw, true)
		return err
	})
	if !a.lost && projected != nil {
		a.chat.onAcp(projected)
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
		log.Warn().Str("session_ref", apperr.DiagnosticRef(a.chat.id)).Msg("external action receipts unavailable")
	}
	return results
}

func (a *actionReader) reconcile(ctx context.Context, prep conversationTurnPrep, out *conversationops.TurnOutput) {
	if a == nil || a.lost || len(a.calls) == 0 || retryObservation(out.Err) || errors.Is(context.Cause(ctx), messageapi.ErrExecutionLost) {
		return
	}
	if prep.resumeID != "" {
		for _, raw := range out.Events {
			if c, receipt := gateway.ActionFrame(raw, a.op); receipt != nil {
				a.seen[c.CallID] = true
			}
		}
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
