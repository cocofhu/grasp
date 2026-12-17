package session

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/rs/zerolog/log"

	"github.com/cocofhu/grasp/internal/apperr"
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
	if s.runtime.Deferred(c.id) {
		// A previous reply still owns the worker. Leave this queued
		// receipt for restoration instead of competing for its slot.
		return false, nil
	}
	language := s.SessionLanguage(c.id)
	status := models.WorkflowTurnFailed
	var result models.WorkflowTurnResult
	if ctx.Err() != nil {
		result.Error = prompts.Text(language, prompts.StatusTurnStopped, nil)
		return true, c.settleWorkflowTurn(ctx, q.ID, models.WorkflowTurnStopped, result)
	}
	ctx = q.Workflow.WithContext(ctx)
	claimed, err := c.claimWorkflowInput(ctx, q)
	if errors.Is(err, soloflow.ErrWorkflowEnded) {
		result.Error = prompts.Text(language, prompts.StatusTurnStopped, nil)
		return true, c.settleWorkflowTurn(ctx, q.ID, models.WorkflowTurnStopped, result)
	}
	if err != nil || !claimed {
		return false, err
	}
	// Bind tools and reattachment to the same session snapshot. A read
	// outage before reattachment says nothing about the running operation.
	row, readErr := s.Load(c.id)
	if !q.RecoveredAt.IsZero() && retrySessionRead(readErr) {
		s.runtime.DeferWorkflowSettlement(c.id)
		log.Error().Err(readErr).Str("turn", q.ID).Msg("defer workflow reattachment after session read failure")
		return false, nil
	}
	defer func() {
		if status == models.WorkflowTurnFailed && result.Error == "" {
			result.Error = prompts.Text(language, prompts.StatusTurnPanicked, nil)
		}
		if saveErr := c.settleWorkflowTurn(ctx, q.ID, status, result); err == nil {
			err = saveErr
		}
		if s.workflowTools != nil && q.AllowCompletion {
			s.workflowTools.EndWorkflowTurn(q.Workflow.RunID)
		}
	}()
	if readErr == nil {
		readErr = c.activateWorkflowTools(q, row)
	}
	if readErr != nil {
		result.Error = prompts.StoredFailureText(language, readErr)
		return false, readErr
	}
	if q.RecoveredAt.IsZero() {
		interrupted, err = c.executeTurn(ctx, q, &result)
	} else {
		interrupted, err = c.recoverWorkflowTurn(ctx, q, row, &result)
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

// A confirmed deletion is terminal. A failed query leaves ownership unknown.
func retrySessionRead(err error) bool {
	var coded *apperr.Error
	return err != nil && !(errors.As(err, &coded) && coded.Code == apperr.SessionNotFound)
}

func (c *soloChat) settleWorkflowTurn(ctx context.Context, id string, status models.WorkflowTurnStatus, result models.WorkflowTurnResult) error {
	err := c.svc.workflowTurns.Settle(context.WithoutCancel(ctx), c.id, id, status, result)
	if err != nil {
		c.svc.runtime.DeferWorkflowSettlement(c.id)
		log.Error().Err(err).Str("turn", id).Msg("persist workflow turn result")
	}
	return err
}

func (c *soloChat) claimWorkflowInput(ctx context.Context, q *soloTurn) (bool, error) {
	ctx = context.WithoutCancel(ctx)
	if !q.RecoveredAt.IsZero() {
		if !c.recheckRecoveredInput(ctx, q) {
			return false, nil
		}
		err := c.checkWorkflowOwner(ctx, *q.Workflow)
		return err == nil, err
	}
	// The FIFO has already removed q. Keep its position and stable ID
	// while reconciling the write instead of abandoning a queued receipt.
	store := c.svc.workflowTurns
	claimed, err := c.retryWorkflowWrite(ctx, *q.Workflow, models.WorkflowTurnQueued, models.WorkflowTurnPreparing, func() (bool, error) {
		return store.Claim(ctx, c.id, *q.Workflow)
	})
	if err != nil && !errors.Is(err, soloflow.ErrWorkflowEnded) {
		log.Error().Err(err).Str("turn", q.ID).Msg("reserve workflow turn")
		return false, prompts.NewError(prompts.SessionFlowUnavailable, nil)
	}
	return claimed, err
}

func (c *soloChat) checkWorkflowOwner(ctx context.Context, scope models.WorkflowTurnScope) error {
	allowed, err := c.svc.workflowTurns.CanDispatch(ctx, c.id, scope.RunID)
	if err != nil {
		c.svc.runtime.DeferWorkflowSettlement(c.id)
		return prompts.NewError(prompts.SessionFlowUnavailable, nil)
	}
	if !allowed {
		return soloflow.ErrWorkflowEnded
	}
	return nil
}

func (c *soloChat) recheckRecoveredInput(ctx context.Context, q *soloTurn) bool {
	saved, err := c.svc.workflowTurns.Find(ctx, c.id, q.ID)
	for retry := 1; err != nil && retry < 3; retry++ {
		time.Sleep(time.Duration(retry) * 25 * time.Millisecond)
		saved, err = c.svc.workflowTurns.Find(ctx, c.id, q.ID)
	}
	if err == nil {
		return saved != nil && saved.Status == models.WorkflowTurnRunning && saved.Scope() == *q.Workflow
	}
	// This operation may still own the active slot. Drain only the in-memory
	// copies and let the next receipt poll restore the entire durable FIFO.
	c.svc.runtime.DeferWorkflowSettlement(c.id)
	log.Error().Err(err).Str("turn", q.ID).Msg("defer workflow reattachment after receipt read failure")
	return false
}

func (c *soloChat) startWorkflowInput(ctx context.Context, scope models.WorkflowTurnScope) error {
	started, err := c.retryWorkflowWrite(ctx, scope, models.WorkflowTurnPreparing, models.WorkflowTurnRunning, func() (bool, error) {
		return c.svc.workflowTurns.Start(ctx, c.id, scope.TurnID)
	})
	if errors.Is(err, soloflow.ErrWorkflowEnded) {
		return err
	}
	if err != nil {
		log.Error().Err(err).Str("turn", scope.TurnID).Msg("dispatch workflow turn")
		return prompts.NewError(prompts.SessionFlowUnavailable, nil)
	}
	if !started {
		return prompts.NewError(prompts.SessionFlowVisitChanged, nil)
	}
	return ctx.Err()
}

// Recheck the same conditional write until its outcome is known. Repeating a
// committed write would affect zero rows and lose the evidence of ownership.
func (c *soloChat) retryWorkflowWrite(ctx context.Context, scope models.WorkflowTurnScope, before, after models.WorkflowTurnStatus, write func() (bool, error)) (bool, error) {
	var cause error
	var changed bool
	for attempt := range 3 {
		if attempt > 0 {
			time.Sleep(time.Duration(attempt) * 25 * time.Millisecond)
		}
		if !changed {
			changed, cause = write()
			if cause == nil {
				if !changed {
					return false, c.checkWorkflowOwner(ctx, scope)
				}
				return true, nil
			}
		}
		row, err := c.svc.workflowTurns.Find(ctx, c.id, scope.TurnID)
		if err != nil {
			cause = err
			continue
		}
		if row == nil || row.Scope() != scope {
			return false, cause
		}
		if row.Status == before {
			changed = false
			continue
		}
		if !changed || row.Status != after {
			return false, nil
		}
		// A lost acknowledgement can outlive the authorizing run. Keep
		// ownership while retrying reads so exhaustion proves non-delivery.
		allowed, err := c.svc.workflowTurns.CanDispatch(ctx, c.id, scope.RunID)
		if err != nil {
			cause = err
			continue
		}
		if !allowed {
			return false, soloflow.ErrWorkflowEnded
		}
		return true, nil
	}
	// No Agent call has happened. A write that affected no rows cannot
	// authorize retiring a reservation owned by another worker.
	allowed := []models.WorkflowTurnStatus{before}
	if changed {
		allowed = append(allowed, after)
	}
	message := prompts.Text(c.svc.SessionLanguage(c.id), prompts.SessionFlowUnavailable, nil)
	err := c.svc.workflowTurns.FailUndispatched(context.WithoutCancel(ctx), c.id, scope, message, allowed...)
	if err != nil {
		c.svc.runtime.DeferWorkflowSettlement(c.id)
	}
	return false, errors.Join(cause, err)
}

func (c *soloChat) recoverWorkflowTurn(ctx context.Context, q *soloTurn, row *models.SoloSession, receipt *models.WorkflowTurnResult) (bool, error) {
	s := c.svc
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

func (c *soloChat) activateWorkflowTools(q *soloTurn, row *models.SoloSession) error {
	s := c.svc
	if row.RunID == nil || *row.RunID != q.Workflow.RunID {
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
		FinishedAt: reply.CreatedAt,
		Text:       reply.Content, Error: reply.Error, Usage: reply.Usage, UsageByModel: reply.UsageByModel,
	})
}
