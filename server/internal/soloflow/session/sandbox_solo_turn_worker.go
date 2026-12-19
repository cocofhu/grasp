package session

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/cocofhu/grasp/internal/acpchunk"
	"github.com/cocofhu/grasp/internal/chatsession"
	"github.com/cocofhu/grasp/internal/lang"
	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/prompts"
	soloturn "github.com/cocofhu/grasp/internal/solo/api/turn"

	sandbox "github.com/cocofhu/grasp/internal/sandboxgw"

	soloapi "github.com/cocofhu/grasp/internal/solo/api"

	solo "github.com/cocofhu/grasp/internal/solo/api/storage"
	"github.com/cocofhu/grasp/internal/soloflow"
	"github.com/rs/zerolog/log"
)

// waitSandbox blocks until the session's sandbox is running. A failed wake is
// retried: the provider may finish resuming after the gateway call timed out.
func (c *soloChat) waitSandbox(ctx context.Context) (uint, *soloapi.Session, error) {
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
			if row.Status == models.SoloStatusRunning {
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

func soloSandboxSessionError(row *soloapi.Session) error {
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
	if !q.ResumeStartedAt.IsZero() {
		return c.resumeTurn(ctx, q)
	}
	return soloflow.ExecuteTurn(sandbox.WithTurnID(ctx, q.ID), q, soloflow.ExecutionSteps[soloTurnPrep]{
		ContextCommand: c.executeContextCommand,
		SaveUser: func(q *soloTurn, started time.Time) (soloflow.SavedTurn, error) {
			if q.HandoffContextID != nil {
				return soloflow.SavedTurn{ID: q.ID, ContextID: *q.HandoffContextID}, nil
			}
			row, err := c.svc.SaveUserMessage(c.id, soloturn.UserTurn{
				Claim: q.Claim, ID: q.ID, Text: q.Text, Images: q.Images, Annotations: q.Annotations,
				PreviewShared: q.PreviewShared, References: q.References,
			}, started, c.svc.pinReferences)
			return soloflow.SavedTurn{ID: row.ID, ContextID: row.ContextID, References: row.References}, err
		},
		PreparationFailed: func(ctx context.Context, user soloflow.SavedTurn, started time.Time, err error) {
			c.svc.RecordPreparationFailure(ctx, c.id, user.ID, user.ContextID, started, err, prompts.StoredFailureText, q.Claim)
		},
		Prepare: c.prepareTurn,
		BuildInput: func(q *soloTurn, refs []models.MessageReference, prep soloTurnPrep) soloflow.TurnInput {
			return c.svc.buildTurnInput(c.id, q, refs, prep)
		},
		BeginChanges: c.svc.beginWorkspaceChanges,
		RunAgent: func(ctx context.Context, prep soloTurnPrep, in soloflow.TurnInput) soloflow.TurnOutput {
			if in.Err == nil {
				// Preparation can outlive our controller. Verify ownership before
				// every dispatch and clear the handoff marker in the same edit.
				dispatch := *q
				dispatch.HandoffContextID = nil
				in.Err = c.sess.CheckpointActive(&dispatch)
			}
			return c.runAgent(ctx, prep, in)
		},
		SaveResult: func(id string, started time.Time, prep soloTurnPrep, in soloflow.TurnInput, out soloflow.TurnOutput) error {
			if errors.Is(out.Err, chatsession.ErrQueueReplaced) {
				return out.Err
			}
			return c.saveResult(id, started, prep, in, out, q.Claim)
		},
	})
}

func (c *soloChat) saveResult(turnID string, started time.Time, prep soloTurnPrep, in soloflow.TurnInput, out soloflow.TurnOutput, claim string) error {
	return c.svc.SaveTurnResult(c.id, turnID, started, soloturn.TurnResult{
		Claim:     claim,
		ContextID: prep.row.ContextID, NoticeBefore: prep.noticeBefore, Execution: prep.execution,
		Text: out.Text, Events: out.Events, Usage: out.Usage, ByModel: out.ByModel,
		Questions: out.Questions, Forms: out.Forms, Status: out.Status, ErrorText: out.ErrorText,
		Failed: out.Err != nil, ResetContext: in.ResetContext,
	}, c.svc.deliveredTurnFiles)
}

// resumeTurn observes one durable operation on the existing bridge. It must
// never rebuild the prompt, write another input or configure a new provider.
func (c *soloChat) resumeTurn(ctx context.Context, q *soloTurn) (bool, error) {
	for delay := 200 * time.Millisecond; ; delay = min(5*time.Second, delay*2) {
		stopped, err := c.observeTurn(ctx, q)
		if !retryObservation(err) {
			return stopped, err
		}
		log.Warn().Err(err).Str("session", c.id).Dur("retry", delay).Msg("reconnecting to existing sandbox operation")
		// A cancellation whose acknowledgement was lost remains pending.
		// Reconnect without reusing the cancelled transport context.
		time.Sleep(delay)
	}
}

func retryObservation(err error) bool {
	return errors.Is(err, sandbox.ErrResumePending) || errors.Is(err, sandbox.ErrConnClosed) || errors.Is(err, context.DeadlineExceeded)
}

func (c *soloChat) observeTurn(ctx context.Context, q *soloTurn) (bool, error) {
	s := c.svc
	row, err := s.Load(c.id)
	if err != nil {
		return false, errors.Join(sandbox.ErrResumePending, err)
	}
	if row.Status != models.SoloStatusRunning || row.ChatID == "" || row.SandboxID == 0 || s.env == nil {
		_, err = s.SettleOwnedTurn(c.id, q.ID, q.Claim)
		return true, err
	}
	applied := *row
	applied.CurrentConfigurationID = row.AppliedConfigurationID
	applied.CurrentModelID = row.AppliedModelID
	applied.CurrentReasoningEffort = row.AppliedReasoningEffort
	applied.CurrentServiceTier = row.AppliedServiceTier
	prep := soloTurnPrep{sandboxID: row.SandboxID, row: row, resumeID: q.ID, execution: s.turnExecutionSnapshot(&applied, q.ResumeStartedAt)}
	c.mu.Lock()
	c.reply = sandbox.Reply{}
	c.events = acpchunk.EventLog{}
	c.sandboxID, c.execution = row.SandboxID, prep.execution
	c.mu.Unlock()
	c.setPhase(SoloPhaseRunning)
	in := soloflow.TurnInput{ResetContext: row.ContextResetPending != "" && row.ContextResetTurnID == q.ID}
	observing := ctx
	if q.CancelOnResume || ctx.Err() != nil {
		observing = sandbox.WithCancelOnResume(context.WithoutCancel(ctx))
	}
	out := c.runAgent(observing, prep, in)
	if retryObservation(out.Err) {
		return false, out.Err
	}
	if errors.Is(out.Err, sandbox.ErrTurnUnavailable) {
		_, err = s.SettleOwnedTurn(c.id, q.ID, q.Claim)
		return true, err
	}
	if errors.Is(out.Err, context.Canceled) && observing.Err() == nil {
		out.Status = models.SoloMessageStatusStopped
		out.ErrorText = prompts.Text(row.Language(), prompts.StatusTurnStopped, nil)
	}
	if err = c.saveResult(q.ID, q.ResumeStartedAt, prep, in, out, q.Claim); err != nil {
		return ctx.Err() != nil, err
	}
	return out.Status == models.SoloMessageStatusStopped, out.Err
}

// soloTurnPrep is what preparing a turn settled: the running sandbox, the
// session row read after any concurrent switch, and the applied model.
type soloTurnPrep struct {
	resumeID  string
	sandboxID uint
	row       *soloapi.Session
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
	prep.execution = s.newTurnExecution(ctx, row, started)
	if s.chat == nil {
		a, err := s.sessionAgent(row)
		if err != nil {
			return prep, false, err
		}
		if prep.execution == nil {
			return prep, false, errors.New("no selected session model")
		}
		effort := prep.execution.ReasoningEffort
		sources, err := s.env.BindChat(ctx, solo.BindingFor(row), a, effort)
		if err != nil {
			return prep, ctx.Err() != nil, err
		}
		s.SaveOpeningEnvironment(row.ID, sources)
		prep.switched = chatModelID(row) != appliedChatModelID(row) || chatConfigurationID(row) != appliedChatConfigurationID(row) || effort != row.AppliedReasoningEffort || row.CurrentServiceTier != row.AppliedServiceTier
		if err := s.RememberAppliedRoute(row.ID, chatConfigurationID(row), chatModelID(row), effort, row.CurrentServiceTier); err != nil {
			return prep, false, err
		}
	}
	if prep.switched {
		// The switch reconnected the agent, which may steer differently.
		c.publishPhase()
	}
	c.mu.Lock()
	c.execution = prep.execution
	c.mu.Unlock()
	if prep.execution != nil {
		c.publishExecution(turnID, prep.execution)
	}
	return prep, false, nil
}

func (c *soloChat) runAgent(ctx context.Context, prep soloTurnPrep, in soloflow.TurnInput) soloflow.TurnOutput {
	s := c.svc
	chat := func(ctx context.Context, id uint, prompt string, images []models.PromptImage) (*models.TokenUsage, models.TokenUsageByModel, error) {
		if s.chat != nil {
			return s.chat.ChatWithTimeout(ctx, id, prompt, images, 0, prep.execution, c.onAcp)
		}
		if prep.resumeID != "" {
			a, err := s.sessionAgent(prep.row)
			if err != nil {
				return nil, nil, err
			}
			return s.env.ResumeTurn(ctx, solo.BindingFor(prep.row), a, prep.resumeID, prep.execution, c.onAcp)
		}
		return s.env.RunChat(ctx, solo.BindingFor(prep.row), prompt, images, prep.execution, c.onAcp)
	}
	askSessionID, takeAsks := func(uint) string { return c.id }, s.takeSoloAsks
	return soloflow.RunAgent(ctx, prep.sandboxID, in, soloflow.AgentSteps{
		AskSessionID: askSessionID,
		TakeAsks:     takeAsks,
		Chat:         chat,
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
