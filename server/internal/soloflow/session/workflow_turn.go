package session

import (
	"context"
	"errors"

	"github.com/cocofhu/grasp/internal/chatsession"
	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/prompts"
	"github.com/rs/zerolog/log"
)

func (c *soloChat) executeWorkflow(ctx context.Context, q *soloTurn) (interrupted bool, err error) {
	s := c.svc
	language := s.SessionLanguage(c.id)
	status := models.WorkflowTurnFailed
	var result models.WorkflowTurnResult
	if ctx.Err() != nil {
		result.Error = prompts.Text(language, prompts.StatusTurnStopped, nil)
		return true, s.workflowTurns.Settle(context.WithoutCancel(ctx), c.id, q.ID, models.WorkflowTurnStopped, result)
	}
	claimed, err := s.workflowTurns.Start(context.WithoutCancel(ctx), c.id, q.ID)
	if err != nil || !claimed {
		return false, err
	}
	defer func() {
		if status == models.WorkflowTurnFailed && result.Error == "" {
			result.Error = prompts.Text(language, prompts.StatusTurnPanicked, nil)
		}
		if saveErr := s.workflowTurns.Settle(context.WithoutCancel(ctx), c.id, q.ID, status, result); saveErr != nil {
			log.Error().Err(saveErr).Str("turn", q.ID).Msg("persist workflow turn result")
			if err == nil {
				err = saveErr
			}
		}
		if s.workflowTools != nil && q.AllowCompletion {
			s.workflowTools.EndWorkflowTurn(q.Workflow.RunID)
		}
	}()
	if rowErr := c.activateWorkflowTools(q); rowErr != nil {
		result.Error = prompts.StoredFailureText(language, rowErr)
		return false, rowErr
	}
	interrupted, err = c.executeTurn(ctx, q, &result)
	switch {
	case interrupted || ctx.Err() != nil:
		status = models.WorkflowTurnStopped
		if result.Error == "" {
			result.Error = prompts.Text(language, prompts.StatusTurnStopped, nil)
		}
	case err != nil:
		if result.Error == "" {
			result.Error = prompts.StoredFailureText(language, err)
		}
	default:
		status = models.WorkflowTurnSucceeded
	}
	return interrupted, err
}

func (c *soloChat) activateWorkflowTools(q *soloTurn) error {
	s := c.svc
	row, err := s.RequireWorkflowSession(c.id)
	if err != nil {
		return err
	}
	if *row.RunID != q.Workflow.RunID {
		return errors.New("workflow session does not own this turn")
	}
	if s.workflowTools != nil {
		caps, language := q.WorkflowCaps, q.WorkflowLang
		if language == "" {
			language = row.Language()
		}
		if caps == nil {
			agent, ok := s.agents.Get(row.AgentName)
			if !ok {
				return agentNotFound(row.AgentName)
			}
			caps = agent.Capabilities
		}
		s.workflowTools.BeginWorkflowTurn(q.Workflow.RunID, q.Workflow.NodeID, caps, language, q.AllowCompletion)
	}
	return nil
}

func (s *SoloService) settleInterruptedWorkflowTurn(ctx context.Context, turn chatsession.WorkflowReceipt) error {
	reply, err := s.WorkflowReply(ctx, turn.SessionID, turn.ID)
	if err != nil {
		return err
	}
	if reply == nil {
		message := prompts.Text(s.SessionLanguage(turn.SessionID), prompts.StatusRestartStopped, nil)
		return s.workflowTurns.Settle(ctx, turn.SessionID, turn.ID, models.WorkflowTurnStopped, models.WorkflowTurnResult{Error: message})
	}
	status := models.WorkflowTurnSucceeded
	switch reply.Status {
	case models.SoloMessageStatusFailed:
		status = models.WorkflowTurnFailed
	case models.SoloMessageStatusStopped:
		status = models.WorkflowTurnStopped
	case models.SoloMessageStatusOK, models.SoloMessageStatusUnset, models.SoloMessageStatusContextNew, models.SoloMessageStatusContextCompact:
	}
	return s.workflowTurns.Settle(ctx, turn.SessionID, turn.ID, status, models.WorkflowTurnResult{
		Text: reply.Content, Error: reply.Error, Usage: reply.Usage, UsageByModel: reply.UsageByModel,
	})
}
