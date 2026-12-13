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
	if limit := deadline(visit, node); !limit.IsZero() && !time.Now().Before(limit) {
		return e.atDeadline(ctx, run, visit, node, session)
	}
	if !run.SessionFlow.AgentReady {
		if err := session.UseAgent(ctx, models.AgentProfile(node.Config)); err != nil {
			var coded *apperr.Error
			if errors.As(err, &coded) && coded.Code == apperr.SandboxBusy {
				return true, nil
			}
			return true, e.retryAgent(ctx, run, visit, node, err)
		}
		return false, e.beginAgent(ctx, run, visit, node)
	}
	if turn := readyToSubmit(run.SessionFlow.Turns); turn != nil {
		return false, e.submit(ctx, run, visit, node, session, *turn)
	}
	for _, turn := range run.SessionFlow.Turns {
		if !turn.Settled {
			return e.settle(ctx, run, visit, node, session, turn)
		}
	}
	return false, e.park(ctx, run, visit)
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
	run, changed, err := e.Records.Edit(ctx, id, func(r *models.Run, v *models.StateRun) (bool, error) {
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
	var first *models.RunSessionTurn
	if !node.Caps.Clarify() || (run.FirstMessage != nil && run.FirstMessageDeliveredAt == nil) {
		input, err := e.Prepare(run, node)
		if err != nil {
			return err
		}
		if node.Caps.Clarify() {
			first = initialTurn(visit.ID, models.RunSessionTurnOpening, *run.FirstMessage)
		} else {
			first = initialTurn(visit.ID, models.RunSessionTurnAutomatic, stepMessage(node))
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
	if queued.Input == nil {
		return fmt.Errorf("workflow request %q has no input", queued.RequestID)
	}
	// Older outboxes held the full interpolated prompt in their first automatic message.
	if queued.Kind == models.RunSessionTurnAutomatic && queued.Instruction == "" && queued.RequestID == run.SessionFlow.Turns[0].RequestID {
		queued.Instruction, queued.InstructionImages = queued.Input.Text, queued.Input.Images
		visible := stepMessage(node)
		queued.Input = &visible
	}
	id, err := session.Submit(ctx, api.Turn{
		RunID: run.ID, NodeID: visit.NodeID, StateRunID: visit.ID, RequestID: queued.RequestID,
		Message: *queued.Input, Instruction: queued.Instruction, InstructionImages: queued.InstructionImages, Annotations: queued.Annotations,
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
	return e.acknowledge(ctx, run, visit, queued.RequestID, id)
}

func (e Engine) acknowledge(ctx context.Context, run models.Run, visit models.StateRun, requestID, id string) error {
	return e.withVisit(ctx, run, visit, func(r *models.Run, _ *models.StateRun) (bool, error) {
		turn := findTurn(r.SessionFlow, requestID)
		if turn == nil || turn.TurnID != "" {
			return false, nil
		}
		turn.TurnID = id
		clearInput(turn)
		if turn.Kind == models.RunSessionTurnOpening {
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
