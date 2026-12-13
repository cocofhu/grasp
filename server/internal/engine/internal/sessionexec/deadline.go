package sessionexec

import (
	"context"
	"time"

	"github.com/cocofhu/grasp/internal/engine/api"
	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/prompts"
)

func deadline(visit models.StateRun, node *models.Node) time.Time {
	minutes, _ := node.Config["timeout"].(float64)
	if value, ok := node.Config["timeout"].(int); ok {
		minutes = float64(value)
	}
	if node.Caps.Clarify() || minutes <= 0 || visit.StartedAt == nil {
		return time.Time{}
	}
	return visit.StartedAt.Add(time.Duration(minutes * float64(time.Minute)))
}

// atDeadline reconciles an existing receipt before cancelling. A restart
// must not send new work just to determine whether the old request arrived.
func (e Engine) atDeadline(ctx context.Context, run models.Run, visit models.StateRun, node *models.Node, session api.Session) (bool, error) {
	for _, turn := range run.SessionFlow.Turns {
		if turn.Settled {
			continue
		}
		if turn.TurnID != "" {
			return e.settle(ctx, run, visit, node, session, turn)
		}
		if lookup, ok := session.(api.RequestSession); ok {
			id, err := lookup.SubmittedID(ctx, turn.RequestID)
			if err != nil {
				return false, err
			}
			if id != "" {
				return false, e.acknowledge(ctx, run, visit, turn.RequestID, id)
			}
		}
		break
	}
	return e.timeout(ctx, run, visit, node, session)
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
