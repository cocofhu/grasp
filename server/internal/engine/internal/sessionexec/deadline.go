package sessionexec

import (
	"context"
	"errors"
	"time"

	"github.com/cocofhu/grasp/internal/engine/api"
	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/prompts"
)

func (e Engine) remaining(flow *models.RunSessionFlow, node *models.Node) time.Duration {
	limit := e.HardCap
	if limit <= 0 {
		limit = 24 * time.Hour
	}
	minutes, _ := node.Config["timeout"].(float64)
	if value, ok := node.Config["timeout"].(int); ok {
		minutes = float64(value)
	}
	if minutes > 0 {
		limit = time.Duration(minutes * float64(time.Minute))
	}
	return limit - flow.AgentElapsed
}

func turnElapsed(start, end time.Time) time.Duration {
	// Never charge preparation, steering or legacy receipts without a dispatch.
	if start.IsZero() || end.Before(start) {
		return 0
	}
	return end.Sub(start)
}

// pollTurns reconciles settled intervals before deciding whether the worker
// has run out of time. Queue order can change after submission, so the first
// outstanding request need not be the one that owns the worker.
func (e Engine) pollTurns(ctx context.Context, run models.Run, visit models.StateRun, node *models.Node, session api.Session) (bool, error) {
	// Compare live work at the start of this poll. A slow read must not
	// turn a timely result committed during the poll into a timeout.
	polledAt := time.Now()
	var started time.Time
	pending := false
	result, err := receiptReader(ctx, session, run.SessionFlow.Turns)
	if err != nil {
		return false, err
	}
	for _, turn := range run.SessionFlow.Turns {
		if turn.Settled || turn.TurnID == "" {
			continue
		}
		pending = true
		receipt, err := result(ctx, turn.TurnID)
		if err != nil {
			return false, err
		}
		// Keep the next reply in the durable outbox until the initial
		// private task can no longer need transferring to it.
		initial := (turn.Kind == models.RunSessionTurnOpening || turn.Kind == models.RunSessionTurnReply) && hasInstruction(turn)
		if receipt == nil {
			if initial {
				return true, nil
			}
			continue
		}
		want := api.TurnScope{RunID: run.ID, StateRunID: visit.ID, NodeID: visit.NodeID, TurnID: turn.TurnID}
		if receipt.Scope != want {
			return false, errors.New("workflow receipt does not belong to its visit")
		}
		status := models.WorkflowTurnStatus(receipt.Status)
		if status.Terminal() {
			// Keep the authoritative receipt until every accepted supplement has
			// been delivered or retired, even if the primary turn finished first.
			if turn.Kind == models.RunSessionTurnAutomatic && pendingSupplement(run.SessionFlow) {
				continue
			}
			return e.settle(ctx, run, visit, node, session, turn, receipt)
		}
		if status == models.WorkflowTurnRunning {
			started = receipt.StartedAt
		} else if initial {
			return true, nil
		}
	}
	if turnElapsed(started, polledAt) >= e.remaining(run.SessionFlow, node) {
		return e.timeout(ctx, run, visit, node, session)
	}
	if turn := readyToSubmit(run.SessionFlow.Turns); turn != nil {
		return false, e.submit(ctx, run, visit, node, session, *turn)
	}
	if pending {
		return true, nil
	}
	return false, e.park(ctx, run, visit)
}

// Batch the waiting queue without loading input, reply or artifact bodies.
// Only the first terminal receipt processed by this step needs a full read.
func receiptReader(ctx context.Context, session api.Session, turns []models.RunSessionTurn) (func(context.Context, string) (*api.TurnResult, error), error) {
	batch, ok := session.(api.StatusSession)
	if !ok {
		return session.Result, nil
	}
	var ids []string
	for _, turn := range turns {
		if !turn.Settled && turn.TurnID != "" {
			ids = append(ids, turn.TurnID)
		}
	}
	if len(ids) < 2 {
		return session.Result, nil
	}
	statuses, err := batch.TurnStatuses(ctx, ids)
	if err != nil {
		return nil, err
	}
	return func(ctx context.Context, id string) (*api.TurnResult, error) {
		row := statuses[id]
		if row != nil && models.WorkflowTurnStatus(row.Status).Terminal() {
			return session.Result(ctx, id)
		}
		return row, nil
	}, nil
}

func (e Engine) timeout(ctx context.Context, run models.Run, visit models.StateRun, node *models.Node, session api.Session) (bool, error) {
	if err := session.Cancel(ctx); err != nil {
		return true, err
	}
	return false, e.withVisit(ctx, run, visit, func(r *models.Run, v *models.StateRun) (bool, error) {
		advance(r, v, node, "", prompts.Text(node.EffectiveLanguage(), prompts.SessionFlowDeadline, nil), false)
		return true, nil
	})
}
