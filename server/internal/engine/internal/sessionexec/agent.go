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
			return false, errors.New("workflow session cannot reopen")
		}
		if err := reopenable.Reopen(ctx); err != nil {
			return true, e.retryAgent(ctx, run, visit, node, err)
		}
		return false, e.withVisit(ctx, run, visit, func(r *models.Run, _ *models.StateRun) (bool, error) {
			r.SessionFlow.Reopen = false
			return true, nil
		})
	}
	if expired(visit, node, time.Now()) {
		if err := session.Cancel(ctx); err != nil {
			return true, err
		}
		return false, e.withVisit(ctx, run, visit, func(r *models.Run, v *models.StateRun) (bool, error) {
			advance(r, v, node, "", prompts.Text(node.EffectiveLanguage(), prompts.SessionFlowDeadline, nil), false)
			return true, nil
		})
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

func (e Engine) retryAgent(ctx context.Context, run models.Run, visit models.StateRun, node *models.Node, cause error) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if errors.Is(cause, api.ErrSessionCapacity) {
		return cause
	}
	return e.withVisit(ctx, run, visit, func(r *models.Run, v *models.StateRun) (bool, error) {
		if r.SessionFlow.Retries >= e.Retries {
			advance(r, v, node, "", prompts.StoredFailureText(node.EffectiveLanguage(), cause), false)
		} else {
			r.SessionFlow.Retries++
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
		kind := models.RunSessionTurnAutomatic
		if node.Caps.Clarify() {
			kind = models.RunSessionTurnOpening
		}
		first = initialTurn(visit.ID, kind, input)
		if kind == models.RunSessionTurnOpening {
			first.Instruction = input.Text
			first.Input = run.FirstMessage
		}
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

func initialTurn(visitID uint, kind models.RunSessionTurnKind, input models.CompositeText) *models.RunSessionTurn {
	return &models.RunSessionTurn{
		RequestID: fmt.Sprintf("visit-%d-%s", visitID, kind), Kind: kind, Input: &input,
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
	id, err := session.Submit(ctx, api.Turn{
		RunID: run.ID, NodeID: visit.NodeID, StateRunID: visit.ID, RequestID: queued.RequestID,
		Message: *queued.Input, Instruction: queued.Instruction, Annotations: queued.Annotations,
		Capabilities: node.Caps, Language: node.EffectiveLanguage(),
		AllowCompletion: queued.Kind == models.RunSessionTurnConfirm || queued.Kind == models.RunSessionTurnAutomatic,
	})
	if err != nil {
		return err
	}
	return e.withVisit(ctx, run, visit, func(r *models.Run, _ *models.StateRun) (bool, error) {
		turn := findTurn(r.SessionFlow, queued.RequestID)
		if turn == nil || turn.TurnID != "" {
			return false, nil
		}
		turn.TurnID = id
		turn.Input, turn.Annotations, turn.Instruction = nil, nil, ""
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

func expired(visit models.StateRun, node *models.Node, now time.Time) bool {
	minutes, _ := node.Config["timeout"].(float64)
	if value, ok := node.Config["timeout"].(int); ok {
		minutes = float64(value)
	}
	return !node.Caps.Clarify() && minutes > 0 && visit.StartedAt != nil &&
		now.Sub(*visit.StartedAt).Minutes() >= minutes
}
