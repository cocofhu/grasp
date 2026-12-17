package session

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/cocofhu/grasp/internal/acpchunk"
	"github.com/cocofhu/grasp/internal/lang"
	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/prompts"
	sandbox "github.com/cocofhu/grasp/internal/sandboxgw"
	"github.com/cocofhu/grasp/internal/solo"
	"github.com/cocofhu/grasp/internal/soloflow"
	"github.com/rs/zerolog/log"
)

// waitSandbox blocks until the session's sandbox is running. A failed wake is
// retried: the provider may finish resuming after the gateway call timed out.
func (c *soloChat) waitSandbox(ctx context.Context) (uint, *models.SoloSession, error) {
	s := c.svc
	wakeFailures := 0
	for {
		row, err := s.Load(c.id)
		if err != nil {
			return 0, nil, err
		}
		if err := soloSandboxSessionError(row); err != nil {
			return 0, nil, err
		}
		if row.SandboxID != 0 {
			if row.Status == models.SoloStatusRunning && s.modelAlign == nil {
				if err := s.sbx.EnsureSoloRunning(ctx, row.SandboxID); err != nil {
					wakeFailures++
					if !c.retrySandboxWake(ctx, err, wakeFailures) {
						return 0, nil, err
					}
					continue
				}
			}
			if err := s.sbx.WaitReady(ctx, row.SandboxID, nil); err != nil {
				return 0, nil, err
			}
			if row.Status == models.SoloStatusRunning {
				return row.SandboxID, row, nil
			}
		}
		select {
		case <-ctx.Done():
			return 0, nil, ctx.Err()
		case <-time.After(time.Second):
		}
	}
}

func (c *soloChat) retrySandboxWake(ctx context.Context, err error, failures int) bool {
	if failures >= soloWakeAttempts || ctx.Err() != nil || errors.Is(err, sandbox.ErrPausePending) {
		return false
	}
	log.Warn().Err(err).Str("session", c.id).Int("attempt", failures).Msg("solo sandbox wake failed; retrying")
	select {
	case <-ctx.Done():
		return false
	case <-time.After(soloWakeRetryDelay):
		return true
	}
}

func soloSandboxSessionError(row *models.SoloSession) error {
	l := row.Language()
	switch row.Status {
	case models.SoloStatusClosed:
		return errors.New(prompts.Text(l, prompts.SoloSessionClosed, nil))
	case models.SoloStatusStopped, models.SoloStatusStopping:
		return errors.New(prompts.Text(l, prompts.SoloSessionStopped, nil))
	case models.SoloStatusError:
		if row.Error != "" {
			return errors.New(row.Error)
		}
		return errors.New(prompts.Text(l, prompts.SoloSandboxStartFailed, nil))
	case models.SoloStatusStarting, models.SoloStatusRunning:
	}
	return nil
}

// execute runs one queued turn on the chatsession worker: save the user
// message, prepare the sandbox and model, build the prompt, call the Agent and
// save the result. The bool reports a turn stopped by its context.
func (c *soloChat) execute(ctx context.Context, q *soloTurn) (bool, error) {
	if q.Workflow != nil {
		return c.executeWorkflow(ctx, q)
	}
	return c.executeTurn(ctx, q, nil)
}

func (c *soloChat) executeTurn(ctx context.Context, q *soloTurn, receipt *models.WorkflowTurnResult) (bool, error) {
	return soloflow.ExecuteTurn(ctx, q, soloflow.ExecutionSteps[soloTurnPrep]{
		ContextCommand: c.executeContextCommand,
		SaveUser: func(q *soloTurn, started time.Time) (soloflow.SavedTurn, error) {
			row, err := c.svc.SaveUserMessage(c.id, solo.UserTurn{
				ID: q.ID, Text: q.Text, Images: q.Images, Annotations: q.Annotations,
				PreviewShared: q.PreviewShared, References: q.References,
			}, started, c.svc.pinReferences)
			return soloflow.SavedTurn{ID: row.ID, ContextID: row.ContextID, References: row.References}, err
		},
		PreparationFailed: func(ctx context.Context, user soloflow.SavedTurn, started time.Time, err error) {
			c.svc.RecordPreparationFailure(ctx, c.id, user.ID, user.ContextID, started, err, prompts.StoredFailureText)
		},
		Prepare: c.prepareTurn,
		BuildInput: func(q *soloTurn, refs []models.MessageReference, prep soloTurnPrep) soloflow.TurnInput {
			return c.svc.buildTurnInput(c.id, q, refs, prep)
		},
		BeginChanges: c.svc.beginWorkspaceChanges,
		RunAgent: func(ctx context.Context, prep soloTurnPrep, in soloflow.TurnInput) soloflow.TurnOutput {
			if q.Workflow != nil {
				ctx = sandbox.WithTurnToolsGeneration(ctx, workflowToolsGeneration(q))
			}
			return c.runAgent(ctx, prep, in, q.Workflow)
		},
		SaveResult: func(turnID string, started time.Time, prep soloTurnPrep, in soloflow.TurnInput, out soloflow.TurnOutput) error {
			err := c.svc.SaveTurnResult(c.id, turnID, started, solo.TurnResult{
				ContextID: prep.row.ContextID, NoticeBefore: prep.noticeBefore, Execution: prep.execution,
				Text: out.Text, Events: out.Events, Usage: out.Usage, ByModel: out.ByModel,
				Questions: out.Questions, Forms: out.Forms, Status: out.Status, ErrorText: out.ErrorText,
				Failed: out.Err != nil, UsedPreamble: in.UsedPreamble, PersistEmpty: receipt != nil,
			}, c.svc.deliveredTurnFiles)
			if receipt == nil {
				return nil
			}
			*receipt = models.WorkflowTurnResult{Text: out.Text, Usage: out.Usage, UsageByModel: out.ByModel, Error: out.ErrorText}
			return err
		},
	})
}

// soloTurnPrep is what preparing a turn settled: the running sandbox, the
// session row read after any concurrent switch, and the applied model.
type soloTurnPrep struct {
	sandboxID uint
	row       *models.SoloSession
	// switched reports that alignment restarted the coding agent.
	switched bool
	// noticeBefore is the model notice an earlier turn left in place.
	noticeBefore string
	execution    *models.ChatExecution
}

// prepareTurn waits for the sandbox, applies the session's model and publishes
// the execution snapshot. stopped is meaningful only with an error.
func (c *soloChat) prepareTurn(ctx context.Context, turnID string, started time.Time) (prep soloTurnPrep, stopped bool, err error) {
	s := c.svc
	pctx, pcancel := context.WithTimeout(ctx, soloPrepareTimeout)
	sandboxID, _, err := c.waitSandbox(pctx)
	pcancel()
	if err == nil && ctx.Err() != nil {
		err = ctx.Err()
	}
	if err != nil {
		return prep, false, err
	}
	// Read again so a switch made while the sandbox was booting, or while an
	// earlier turn was still generating, is the one this turn applies.
	row, err := s.Load(c.id)
	if err != nil {
		return prep, false, err
	}
	c.mu.Lock()
	c.sandboxID = sandboxID
	c.mu.Unlock()
	c.setPhase(SoloPhaseRunning)

	prep = soloTurnPrep{sandboxID: sandboxID, row: row, noticeBefore: strings.TrimSpace(string(row.ModelNotice))}
	if prep.switched, err = s.alignSessionModel(ctx, c, sandboxID, row); err != nil {
		return prep, ctx.Err() != nil, err
	}
	if prep.switched {
		// The switch reconnected the agent, which may steer differently.
		c.publishPhase()
	}
	if row.ContextResetPending != "" {
		if err := s.sbx.RestartSoloAgent(ctx, sandboxID); err != nil {
			return prep, ctx.Err() != nil, prompts.NewError(prompts.StatusReopenFailed, prompts.Args{"Detail": err})
		}
	}
	prep.execution = s.turnExecutionSnapshot(row, sandboxID, started)
	c.mu.Lock()
	c.execution = prep.execution
	c.mu.Unlock()
	if prep.execution != nil {
		c.publishExecution(turnID, prep.execution)
	}
	return prep, false, nil
}

// Each visit has a frozen tool set with two variants. A confirmation adds
// node_complete, and a retry may return to the restricted conversation.
// The same visit and permission survive reconnects without a process counter.
func workflowToolsGeneration(q *soloTurn) uint {
	generation := q.Workflow.StateRunID << 1
	if q.AllowCompletion {
		generation++
	}
	return generation
}

// runAgent sends the prompt (unless building it failed), collects the asks and
// streamed reply, and classifies how the turn ended.
func (c *soloChat) runAgent(ctx context.Context, prep soloTurnPrep, in soloflow.TurnInput, scope *models.WorkflowTurnScope) soloflow.TurnOutput {
	return c.collectAgentReply(ctx, prep, in, scope,
		func(ctx context.Context, id uint, prompt string, images []models.PromptImage) (*models.TokenUsage, models.TokenUsageByModel, error) {
			if scope != nil {
				if err := c.startWorkflowInput(ctx, *scope); err != nil {
					return nil, nil, err
				}
			}
			return c.svc.chat.ChatWithTimeout(ctx, id, prompt, images, 0, prep.execution, c.onAcp)
		})
}

func (c *soloChat) collectAgentReply(ctx context.Context, prep soloTurnPrep, in soloflow.TurnInput, scope *models.WorkflowTurnScope, chat func(context.Context, uint, string, []models.PromptImage) (*models.TokenUsage, models.TokenUsageByModel, error)) soloflow.TurnOutput {
	s := c.svc
	askRunID, takeAsks := s.soloAskRunID, s.takeSoloAsks
	if scope != nil && s.workflowTools != nil {
		askRunID = func(uint) string { return scope.RunID }
		takeAsks = func(runID string) ([]models.ReactQuestion, []models.ReactForm) {
			return s.workflowTools.TakePendingQuestions(runID, scope.NodeID), s.workflowTools.TakePendingForms(runID, scope.NodeID)
		}
	}
	return soloflow.RunAgent(ctx, prep.sandboxID, in, soloflow.AgentSteps{
		AskRunID: askRunID,
		TakeAsks: takeAsks,
		Chat:     chat,
		DrainReply: func() (string, []json.RawMessage) {
			c.mu.Lock()
			text, frames := strings.TrimSpace(c.reply.Text()), c.events.Frames()
			c.events = acpchunk.EventLog{}
			c.mu.Unlock()
			return text, frames
		},
		Language:    func() lang.Tag { return prep.row.Language() },
		FailureText: func(err error) string { return prompts.StoredFailureText(prep.row.Language(), err) },
	})
}
