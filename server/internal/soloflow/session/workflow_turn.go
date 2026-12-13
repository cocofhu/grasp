package session

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/rs/zerolog/log"

	"github.com/cocofhu/grasp/internal/chatsession"
	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/prompts"
	"github.com/cocofhu/grasp/internal/solo"
	"github.com/cocofhu/grasp/internal/soloflow"
)

type workflowTurnRecovery interface {
	RecoverWorkflowTurn(context.Context, uint, *models.ChatExecution, func(json.RawMessage)) (*models.TokenUsage, models.TokenUsageByModel, error)
}

func (s *SoloService) canRecoverWorkflowTurn(ctx context.Context, turn chatsession.WorkflowReceipt) (bool, error) {
	if _, ok := s.chat.(workflowTurnRecovery); !ok {
		return false, nil
	}
	reply, err := s.WorkflowReply(ctx, turn.SessionID, turn.ID)
	return reply == nil, err
}

func (c *soloChat) executeWorkflow(ctx context.Context, q *soloTurn) (interrupted bool, err error) {
	s := c.svc
	language := s.SessionLanguage(c.id)
	status := models.WorkflowTurnFailed
	var result models.WorkflowTurnResult
	if ctx.Err() != nil {
		result.Error = prompts.Text(language, prompts.StatusTurnStopped, nil)
		return true, s.workflowTurns.Settle(context.WithoutCancel(ctx), c.id, q.ID, models.WorkflowTurnStopped, result)
	}
	ctx = q.Workflow.WithContext(ctx)
	claimed, err := c.claimWorkflowInput(ctx, q)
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
	if q.RecoveredAt.IsZero() {
		interrupted, err = c.executeTurn(ctx, q, &result)
	} else {
		interrupted, err = c.recoverWorkflowTurn(ctx, q, &result)
	}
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

func (c *soloChat) claimWorkflowInput(ctx context.Context, q *soloTurn) (bool, error) {
	ctx = context.WithoutCancel(ctx)
	if q.RecoveredAt.IsZero() {
		return c.svc.workflowTurns.Start(ctx, c.id, q.ID)
	}
	saved, err := c.svc.WorkflowTurn(ctx, c.id, q.ID)
	return saved != nil && saved.Status == models.WorkflowTurnRunning && saved.Scope() == *q.Workflow, err
}

func (c *soloChat) recoverWorkflowTurn(ctx context.Context, q *soloTurn, receipt *models.WorkflowTurnResult) (bool, error) {
	s := c.svc
	row, err := s.RequireWorkflowSession(c.id)
	if err != nil {
		return false, err
	}
	recovery, ok := s.chat.(workflowTurnRecovery)
	if !ok || row.SandboxID == 0 {
		return false, prompts.NewError(prompts.StatusRestartStopped, nil)
	}
	execution := s.turnExecutionSnapshot(row, row.SandboxID, q.RecoveredAt)
	c.mu.Lock()
	c.sandboxID, c.execution = row.SandboxID, execution
	c.mu.Unlock()
	c.setPhase(SoloPhaseRunning)
	if execution != nil {
		c.publishExecution(q.ID, execution)
	}
	prep := soloTurnPrep{row: row, sandboxID: row.SandboxID, execution: execution, noticeBefore: string(row.ModelNotice)}
	out := c.collectAgentReply(ctx, prep, soloflow.TurnInput{}, q.Workflow,
		func(ctx context.Context, id uint, _ string, _ []models.PromptImage) (*models.TokenUsage, models.TokenUsageByModel, error) {
			return recovery.RecoverWorkflowTurn(ctx, id, execution, c.onAcp)
		})
	*receipt = models.WorkflowTurnResult{Text: out.Text, Error: out.ErrorText, Usage: out.Usage, UsageByModel: out.ByModel}
	saveErr := s.SaveTurnResult(c.id, q.ID, q.RecoveredAt, solo.TurnResult{
		ContextID: row.ContextID, NoticeBefore: prep.noticeBefore, Execution: execution,
		Text: out.Text, Events: out.Events, Usage: out.Usage, ByModel: out.ByModel,
		Questions: out.Questions, Forms: out.Forms, Status: out.Status, ErrorText: out.ErrorText,
		Failed: out.Err != nil, PersistEmpty: true,
	}, s.deliveredTurnFiles)
	return ctx.Err() != nil, errors.Join(out.Err, saveErr)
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
