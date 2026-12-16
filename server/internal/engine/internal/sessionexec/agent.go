package sessionexec

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/cocofhu/grasp/internal/apperr"
	"github.com/cocofhu/grasp/internal/engine/api"
	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/prompts"
)

func (e Engine) stepAgent(ctx context.Context, run models.Run, visit models.StateRun, node *models.Node) (bool, error) {
	session, err := e.session(ctx, run, node)
	if err != nil {
		return true, e.retryAgent(ctx, run, visit, node, err)
	}
	if run.SessionID == "" {
		return false, e.attach(ctx, run.ID, session)
	}
	if run.SessionFlow.Reopen {
		return e.reopen(ctx, run, visit, node, session)
	}
	if !run.SessionFlow.AgentReady {
		if err := session.UseAgent(ctx, models.AgentProfile(node.Config), node.EffectiveLanguage()); err != nil {
			var coded *apperr.Error
			if errors.As(err, &coded) && coded.Code == apperr.SandboxBusy {
				return true, nil
			}
			return true, e.retryAgent(ctx, run, visit, node, err)
		}
		return false, e.beginAgent(ctx, run, visit, node)
	}
	return e.pollTurns(ctx, run, visit, node, session)
}

// A retry can acquire a new resident even if its session was already closed.
// Serialize that acquisition with CloseCancelled, including the cursor check.
func (e Engine) reopen(ctx context.Context, run models.Run, visit models.StateRun, node *models.Node, session api.Session) (bool, error) {
	defer e.LockSession(run.ID)()
	current, active, err := e.Records.Read(ctx, run.ID)
	if err != nil {
		return false, err
	}
	if current.Status != models.RunStatusRunning || current.Attempt != run.Attempt || active.ID != visit.ID ||
		current.SessionID != run.SessionID || !current.SessionFlow.Reopen {
		return false, nil
	}
	reopenable, ok := session.(api.ReopenableSession)
	if !ok {
		return true, e.retryAgent(ctx, run, visit, node, errors.New("workflow session cannot reopen"))
	}
	if err := reopenable.Reopen(ctx); err != nil {
		return true, e.retryAgent(ctx, run, visit, node, err)
	}
	return false, e.withVisit(ctx, run, visit, func(r *models.Run, _ *models.StateRun) (bool, error) {
		r.SessionFlow.Reopen = false
		return true, nil
	})
}

func readyToSubmit(turns []models.RunSessionTurn) *models.RunSessionTurn {
	earlierPending := false
	for i := range turns {
		turn := &turns[i]
		if turn.Settled {
			continue
		}
		if turn.TurnID == "" && (turn.Kind != models.RunSessionTurnConfirm || !earlierPending || turn.Abort) {
			return turn
		}
		earlierPending = true
	}
	return nil
}

func (e Engine) attach(ctx context.Context, id string, session api.Session) error {
	run, changed, err := e.Records.Edit(ctx, id, func(_ context.Context, r *models.Run, v *models.StateRun) (bool, error) {
		if r.SessionID != "" {
			if r.SessionID != session.ID() {
				return false, fmt.Errorf("workflow provider returned conflicting session ids")
			}
			return false, nil
		}
		r.SessionID = session.ID()
		r.SessionFlow.CloseQueued = r.Status == models.RunStatusCancelled
		if r.Status == models.RunStatusRunning && v.ID != 0 {
			// The first visit may have spent time queued for session capacity.
			now := time.Now()
			v.StartedAt = &now
		}
		return true, nil
	})
	if err == nil && changed {
		e.publish(run)
		if run.SessionFlow.CloseQueued {
			return e.CloseCancelled(ctx, run)
		}
	}
	return err
}

// A session that rejected work before admission must be reopened. Transport
// errors are ambiguous and must keep the original request id for recovery.
func requiresReopen(err error) bool {
	var coded *apperr.Error
	return errors.As(err, &coded) && (coded.Code == apperr.SessionError ||
		coded.Code == apperr.SessionClosed || coded.Code == apperr.SessionStopped)
}

func (e Engine) retryAgent(ctx context.Context, run models.Run, visit models.StateRun, node *models.Node, cause error) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if errors.Is(cause, api.ErrSessionCapacity) {
		return cause
	}
	return e.withVisit(ctx, run, visit, func(r *models.Run, v *models.StateRun) (bool, error) {
		reopen := requiresReopen(cause)
		if r.SessionFlow.Retries >= e.Retries {
			failure := prompts.StoredFailureText(node.EffectiveLanguage(), cause)
			if reopen {
				failure = prompts.Text(node.EffectiveLanguage(), prompts.SessionFlowUnavailable, nil)
			}
			advance(r, v, node, "", failure, false)
		} else {
			r.SessionFlow.Retries++
			if reopen && r.SessionID != "" {
				r.SessionFlow.Reopen = true
			}
		}
		return true, nil
	})
}

func (e Engine) beginAgent(ctx context.Context, run models.Run, visit models.StateRun, node *models.Node) error {
	first := openingTurn(run, visit.ID, node)
	if first != nil {
		input, err := e.Prepare(run, node)
		if err != nil {
			return err
		}
		first.Instruction, first.InstructionImages = input.Text, input.Images
	}
	return e.withVisit(ctx, run, visit, func(r *models.Run, v *models.StateRun) (bool, error) {
		if r.SessionFlow.AgentReady {
			return false, nil
		}
		if v.SandboxReadyAt == nil {
			now := time.Now()
			v.SandboxReadyAt = &now
		}
		r.SessionFlow.AgentReady = true
		r.SessionFlow.Retries = 0
		if first != nil {
			r.SessionFlow.Turns = append(r.SessionFlow.Turns, *first)
		}
		return true, nil
	})
}

// OpeningRecipient follows the validated success path. A rollback-only node
// may never run, and an automatic step can precede the first dialogue.
func OpeningRecipient(graph models.Graph) *models.Node {
	next := make(map[string]string, len(graph.Edges))
	for _, edge := range graph.Edges {
		if edge.KindOrDefault() == models.EdgeSuccess {
			next[edge.Source] = edge.Target
		}
	}
	for node := graph.StartNode(); node != nil && node.Type != models.NodeTypeOutput; node = graph.FindNode(next[node.ID]) {
		if node.Type == models.NodeTypeAgent && node.Caps.Clarify() {
			return node
		}
	}
	return nil
}

func openingTurn(run models.Run, visitID uint, node *models.Node) *models.RunSessionTurn {
	if !node.Caps.Clarify() {
		return initialTurn(visitID, models.RunSessionTurnAutomatic, stepMessage(node))
	}
	if run.FirstMessage != nil && run.FirstMessageDeliveredAt == nil {
		// A rollback can visit a different dialogue before the success path
		// reaches the Agent whose inputs were validated at launch.
		if recipient := OpeningRecipient(run.Graph); recipient != nil && recipient.ID == node.ID {
			return initialTurn(visitID, models.RunSessionTurnOpening, *run.FirstMessage)
		}
	}
	// Keep a manually started first dialogue idle. Subsequent Agents need
	// their own task and handoff before asking the user for clarification.
	if run.FirstMessageDeliveredAt == nil && run.SessionFlow.Handoff == "" && !hasCompletedAgent(run) {
		return nil
	}
	turn := initialTurn(visitID, models.RunSessionTurnOpening, stepMessage(node))
	turn.GeneratedOpening = true
	return turn
}

func hasCompletedAgent(run models.Run) bool {
	for _, node := range run.Graph.Nodes {
		if node.Type == models.NodeTypeAgent && run.SessionFlow.Completed[node.ID] {
			return true
		}
	}
	return false
}

func stepMessage(node *models.Node) models.CompositeText {
	return models.CompositeText{Text: prompts.Text(node.EffectiveLanguage(), prompts.SessionFlowStep, nil)}
}

func initialTurn(visitID uint, kind models.RunSessionTurnKind, input models.CompositeText) *models.RunSessionTurn {
	return &models.RunSessionTurn{
		RequestID: models.WorkflowInitialRequest(visitID, kind), Kind: kind, Input: &input,
	}
}

func (e Engine) submit(ctx context.Context, run models.Run, visit models.StateRun, node *models.Node, session api.Session, queued models.RunSessionTurn) error {
	if queued.Abort {
		if err := session.Cancel(ctx); err != nil {
			return err
		}
		return e.withVisit(ctx, run, visit, func(r *models.Run, _ *models.StateRun) (bool, error) {
			turn := findTurn(r.SessionFlow, queued.RequestID)
			if turn == nil {
				return false, nil
			}
			turn.Abort = false
			return true, nil
		})
	}
	normalizeAutomaticInput(run.SessionFlow, node, &queued)
	if lookup, ok := session.(api.RequestSession); ok {
		id, err := lookup.SubmittedID(ctx, queued.RequestID)
		if err != nil {
			return err
		}
		if id != "" {
			return e.acknowledge(ctx, run, visit, queued, id)
		}
	}
	if queued.Input == nil {
		return fmt.Errorf("workflow request %q has no input", queued.RequestID)
	}
	id, err := session.Submit(ctx, api.Turn{
		RunID: run.ID, NodeID: visit.NodeID, StateRunID: visit.ID, RequestID: queued.RequestID,
		Message: *queued.Input, Instruction: deliveryInstruction(queued), InstructionImages: queued.InstructionImages, Annotations: queued.Annotations,
		Capabilities: node.Caps, Language: node.EffectiveLanguage(),
		AllowCompletion: queued.Kind == models.RunSessionTurnConfirm || queued.Kind == models.RunSessionTurnAutomatic,
	})
	if err != nil {
		if requiresReopen(err) {
			return e.retryAgent(ctx, run, visit, node, err)
		}
		if invalidInput(err) {
			return e.rejectInput(ctx, run, visit, node, queued)
		}
		return err
	}
	return e.acknowledge(ctx, run, visit, queued, id)
}

// Older outboxes held the interpolated instruction in the first visible
// message. Normalize before submission and before retaining it for a retry.
func normalizeAutomaticInput(flow *models.RunSessionFlow, node *models.Node, turn *models.RunSessionTurn) {
	if turn.Kind == models.RunSessionTurnAutomatic && turn.Input != nil && turn.Instruction == "" && turn.RequestID == flow.Turns[0].RequestID {
		turn.Instruction, turn.InstructionImages = turn.Input.Text, turn.Input.Images
		visible := stepMessage(node)
		turn.Input = &visible
	}
}

func (e Engine) acknowledge(ctx context.Context, run models.Run, visit models.StateRun, queued models.RunSessionTurn, id string) error {
	return e.withVisit(ctx, run, visit, func(r *models.Run, _ *models.StateRun) (bool, error) {
		turn := findTurn(r.SessionFlow, queued.RequestID)
		if turn == nil || turn.TurnID != "" {
			return false, nil
		}
		// A queue acknowledgement does not prove that the Agent saw the
		// request. Keep retryable inputs private until the receipt settles.
		if turn.Kind == models.RunSessionTurnAutomatic || turn.Kind == models.RunSessionTurnConfirm {
			*turn = queued
		} else {
			// Never replay the user's opening message. Its task context is
			// still needed if preparation fails before the Agent is called.
			turn.Input, turn.Annotations = nil, nil
		}
		turn.TurnID = id
		if turn.Kind == models.RunSessionTurnOpening && !turn.GeneratedOpening {
			now := time.Now()
			r.FirstMessageDeliveredAt = &now
		}
		return true, nil
	})
}

func findTurn(flow *models.RunSessionFlow, requestID string) *models.RunSessionTurn {
	for i := range flow.Turns {
		if flow.Turns[i].RequestID == requestID {
			return &flow.Turns[i]
		}
	}
	return nil
}

func (e Engine) park(ctx context.Context, run models.Run, visit models.StateRun) error {
	return e.withVisit(ctx, run, visit, func(r *models.Run, v *models.StateRun) (bool, error) {
		for _, turn := range r.SessionFlow.Turns {
			if !turn.Settled {
				return false, nil
			}
		}
		r.Status, v.Status = models.RunStatusWaitingHuman, models.NodeRunStatusWaitingHuman
		now := time.Now()
		trace(r, models.TraceEntry{NodeID: v.NodeID, Event: models.TraceEventPause, Iteration: v.Iteration}, now)
		return true, nil
	})
}
