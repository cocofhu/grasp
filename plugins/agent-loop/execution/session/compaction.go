package session

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/cocofhu/grasp/plugins/agent-loop/chatcmd"
	conversationops "github.com/cocofhu/grasp/plugins/agent-loop/execution"
	"github.com/cocofhu/grasp/plugins/agent-loop/execution/selection"
	turnqueue "github.com/cocofhu/grasp/plugins/conversation/queue"
	conversationapi "github.com/cocofhu/grasp/plugins/conversation/records/api"
	messageapi "github.com/cocofhu/grasp/plugins/conversation/records/api/message"
	conversationturn "github.com/cocofhu/grasp/plugins/conversation/records/api/turn"
	"github.com/cocofhu/grasp/plugins/sandbox/gateway"
)

// Resolve only at the FIFO head. A reset, a new model or a cold worker must
// consume the platform history on the next prompt, never summarize a new CLI.
func (c *conversationChat) compactTurn(ctx context.Context, q *conversationTurn, started time.Time) (bool, error) {
	s := c.svc
	row, err := s.Load(c.id)
	if err != nil {
		return false, err
	}
	if err = s.authorize(ctx, row.UserID); err != nil {
		return false, err
	}
	if err = s.checkSender(ctx, c.id, q); err != nil {
		return false, err
	}
	history, err := s.HasContextHistory(ctx, c.id, row.ContextID)
	if err != nil {
		return false, err
	}
	result := conversationturn.Compaction{Mode: conversationturn.CompactExcerpt, State: conversationturn.CompactPending}
	var prep conversationTurnPrep
	var generation uint64
	if !history || row.ContextResetPending == chatcmd.New {
		result = conversationturn.Compaction{Mode: conversationturn.CompactNative, State: conversationturn.CompactSkipped}
	} else if s.env != nil && row.SandboxID != 0 && row.ChatID != "" && sameCompactRoute(row) {
		prep, generation, err = c.prepareCompact(ctx, q, row, started)
		if err != nil {
			result = conversationturn.Compaction{Mode: conversationturn.CompactNative, State: conversationturn.CompactFailed}
		} else if generation != 0 {
			result = conversationturn.Compaction{Mode: conversationturn.CompactNative, State: conversationturn.CompactRunning}
		}
	}
	if errors.Is(context.Cause(ctx), messageapi.ErrExecutionLost) {
		return false, turnqueue.ErrQueueReplaced
	}
	if ctx.Err() != nil {
		result = conversationturn.Compaction{Mode: conversationturn.CompactNative, State: conversationturn.CompactCancelled}
	}
	if check := s.checkSender(ctx, c.id, q); check != nil && ctx.Err() == nil {
		return false, check
	}
	change := conversationapi.ContextChange{Admitted: q.ClientMessageID != "", TurnID: q.ID, Claim: q.Claim, Text: q.Text, ContextID: row.ContextID, Pending: chatcmd.Compact, Compaction: &result}
	if writeErr := c.retryTurnStore(ctx, q, func() error { return s.WriteContextChange(context.WithoutCancel(ctx), c.id, change, started) }); writeErr != nil {
		return ctx.Err() != nil, writeErr
	}
	if result.State != conversationturn.CompactRunning {
		return ctx.Err() != nil, err
	}
	c.publish(conversationturn.CompactionEvent, map[string]any{"userMsgId": q.ID})
	ctx, err = c.prepareDispatch(gateway.WithCompaction(ctx, generation), q, prep)
	if err != nil {
		if errors.Is(err, turnqueue.ErrQueueReplaced) {
			return false, err
		}
		result.State = conversationturn.CompactFailed
		if ctx.Err() != nil {
			result.State = conversationturn.CompactCancelled
		}
		return ctx.Err() != nil, c.commitResult(ctx, q, started, conversationturn.TurnResult{Compaction: &result, ContextID: row.ContextID})
	}
	ctx = c.turnStream(ctx, q.ID, 0, nil)
	out := c.runAgent(ctx, prep, conversationops.TurnInput{})
	if errors.Is(context.Cause(ctx), messageapi.ErrExecutionLost) || errors.Is(out.Err, turnqueue.ErrQueueReplaced) {
		return false, turnqueue.ErrQueueReplaced
	}
	if errors.Is(out.Err, gateway.ErrResumePending) {
		return c.resumeDispatched(ctx, q, started)
	}
	if err = c.saveResult(ctx, q, started, prep, conversationops.TurnInput{}, out); err != nil {
		return ctx.Err() != nil, err
	}
	return ctx.Err() != nil, out.Err
}

func sameCompactRoute(row *conversationapi.Session) bool {
	return row.ContextResetPending == "" && selection.ModelID(row) == row.AppliedModelID &&
		selection.ConfigurationID(row) == row.AppliedConfigurationID && row.CurrentServiceTier == row.AppliedServiceTier
}

// Binding refreshes the worker handshake after the previous turn. Do not
// apply a pending route or reset as a side effect of testing capability.
func (c *conversationChat) prepareCompact(ctx context.Context, q *conversationTurn, prior *conversationapi.Session, started time.Time) (conversationTurnPrep, uint64, error) {
	ctx, cancel := context.WithTimeout(ctx, conversationPrepareTimeout)
	defer cancel()
	id, row, err := c.waitSandbox(ctx)
	if err != nil {
		return conversationTurnPrep{}, 0, err
	}
	if id != prior.SandboxID || row.ChatID != prior.ChatID || row.ContextID != prior.ContextID || !sameCompactRoute(row) {
		return conversationTurnPrep{}, 0, nil
	}
	prep := conversationTurnPrep{row: row, sandboxID: id, execution: c.svc.newTurnExecution(ctx, row, started)}
	if prep.execution == nil || prep.execution.ReasoningEffort != row.AppliedReasoningEffort {
		return prep, 0, nil
	}
	if err := c.svc.backend.Bind(ctx, row, prep.execution); err != nil {
		return prep, 0, err
	}
	client := c.svc.env.SessionClient(c.id)
	if client == nil || client.ChatID() != row.ChatID || client.WorkerGeneration() == "" || client.CompactGeneration() == 0 {
		return prep, 0, nil
	}
	q.WorkerGeneration, q.WorkerChatID, q.RuntimeBinding = client.WorkerGeneration(), client.ChatID(), client.RuntimeBinding()
	c.mu.Lock()
	c.sandboxID, c.execution = id, prep.execution
	c.mu.Unlock()
	return prep, client.CompactGeneration(), nil
}

// Decode only evidence belonging to this operation. Persist the minimal
// completion envelope needed by FinalPosition, never native session IDs,
// summaries, provider diagnostics or arbitrary fields from the wire.
func compactOutcome(id string, events []json.RawMessage) (*conversationturn.Compaction, []json.RawMessage) {
	const eventOp, commandEvent, doneEvent = "event", "context_command", "prompt_done"
	pos := gateway.FinalPosition(id, events)
	result := &conversationturn.Compaction{Mode: conversationturn.CompactNative, State: conversationturn.CompactUnknown}
	if pos <= 0 {
		return result, nil
	}
	op := gateway.TurnOperation(id)
	done, _ := json.Marshal(map[string]any{"op": eventOp, "opId": op, "turnSeq": pos, "data": map[string]string{"type": doneEvent}})
	var matched bool
	for _, raw := range events {
		var frame struct {
			Op, OpID string
			TurnSeq  int
			Data     struct {
				Type, Command, OpID string
				UsagePartial        bool
				Compaction          conversationturn.Compaction
			}
		}
		if json.Unmarshal(raw, &frame) != nil || frame.Op != eventOp || frame.OpID != op || frame.TurnSeq <= 0 {
			continue
		}
		if frame.TurnSeq == pos && frame.Data.Type == doneEvent {
			result.UsagePartial = frame.Data.UsagePartial
			break
		}
		if frame.TurnSeq >= pos || frame.Data.Type != commandEvent || frame.Data.Command != "/compact" || frame.Data.OpID != op {
			continue
		}
		if matched {
			// Conflicting evidence cannot grant permission for a second operation.
			result = &conversationturn.Compaction{Mode: conversationturn.CompactNative, State: conversationturn.CompactUnknown}
			continue
		}
		matched = true
		applyCompactEvidence(result, frame.Data.Compaction)
	}
	return result, []json.RawMessage{done}
}

func applyCompactEvidence(result *conversationturn.Compaction, evidence conversationturn.Compaction) {
	if !evidence.NativeOutcome() {
		return
	}
	result.State = evidence.State
	if evidence.State != conversationturn.CompactCompleted {
		return
	}
	result.Trimmed = evidence.Trimmed
	if evidence.BeforeTokens != nil && *evidence.BeforeTokens >= 0 {
		result.BeforeTokens = evidence.BeforeTokens
	}
	if evidence.AfterTokens != nil && *evidence.AfterTokens >= 0 {
		result.AfterTokens = evidence.AfterTokens
	}
}
