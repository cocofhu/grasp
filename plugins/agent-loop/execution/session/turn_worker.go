package session

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/rs/zerolog/log"
	"gorm.io/gorm"

	apperr "github.com/cocofhu/grasp/kernel/errors"
	"github.com/cocofhu/grasp/kernel/i18n"
	"github.com/cocofhu/grasp/plugins/agent-loop/chatcmd"
	conversationops "github.com/cocofhu/grasp/plugins/agent-loop/execution"
	"github.com/cocofhu/grasp/plugins/agent-loop/execution/selection"
	"github.com/cocofhu/grasp/plugins/agent-loop/internal/acpchunk"
	agentloopmsg "github.com/cocofhu/grasp/plugins/agent-loop/messages"
	conversationcodes "github.com/cocofhu/grasp/plugins/conversation/api/errcodes"
	conversationmsg "github.com/cocofhu/grasp/plugins/conversation/messages"
	turnqueue "github.com/cocofhu/grasp/plugins/conversation/queue"
	conversationapi "github.com/cocofhu/grasp/plugins/conversation/records/api"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/chatref"
	messageapi "github.com/cocofhu/grasp/plugins/conversation/records/api/message"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/sessionstate"
	conversationrecords "github.com/cocofhu/grasp/plugins/conversation/records/api/storage"
	conversationturn "github.com/cocofhu/grasp/plugins/conversation/records/api/turn"
	"github.com/cocofhu/grasp/plugins/sandbox/gateway"
	sandboxops "github.com/cocofhu/grasp/plugins/sandbox/manager"
	"github.com/cocofhu/grasp/plugins/storage/blob"
	"github.com/cocofhu/grasp/plugins/usage/api/tokens"
)

// waitSandbox blocks until the session's sandbox is running. A failed wake is
// retried: the provider may finish resuming after the gateway call timed out.
func (c *conversationChat) waitSandbox(ctx context.Context) (uint, *conversationapi.Session, error) {
	s := c.svc
	wakeFailures := 0
	for {
		row, err := s.Load(c.id)
		if err != nil {
			return 0, nil, err
		}
		if err := s.authorize(ctx, row.UserID); err != nil {
			return 0, nil, err
		}
		if err := conversationSandboxSessionError(row); err != nil {
			return 0, nil, err
		}
		if row.SandboxID != 0 {
			if row.Status == sessionstate.Running {
				if err := s.sbx.Wake(sandboxops.WithChatWake(ctx, row.ID, row.ChatID), row.SandboxID); err != nil {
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
			if row.Status == sessionstate.Running {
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

func (c *conversationChat) retrySandboxWake(ctx context.Context, err error, failures int) bool {
	if failures >= conversationWakeAttempts || ctx.Err() != nil || errors.Is(err, gateway.ErrPausePending) {
		return false
	}
	log.Ctx(ctx).Warn().Err(err).Str("session_ref", apperr.DiagnosticRef(c.id)).Int("attempt", failures).Msg("conversation sandbox wake failed; retrying")
	select {
	case <-ctx.Done():
		return false
	case <-time.After(conversationWakeRetryDelay):
		return true
	}
}

func conversationSandboxSessionError(row *conversationapi.Session) error {
	l := i18n.EN
	switch row.Status {
	case sessionstate.Closed, sessionstate.Closing:
		return errors.New(i18n.Text(l, agentloopmsg.ConversationClosed, nil))
	case sessionstate.Error:
		if row.Error != "" {
			return errors.New(row.Error)
		}
		return errors.New(i18n.Text(l, agentloopmsg.ConversationSandboxStartFailed, nil))
	case sessionstate.Starting, sessionstate.Running:
	}
	return nil
}

// execute runs one queued turn on the turnqueue worker: publish the user
// message, prepare the sandbox and model, build the prompt, call the Agent and
// save the result. The bool reports a turn stopped by its context.
func (c *conversationChat) execute(ctx context.Context, q *conversationTurn) (bool, error) {
	started := time.Now()
	recordExecution(ctx, q.ID, "claim", "started", 0, 0, nil)
	stopped, err := c.runClaimed(ctx, q)
	outcome := "returned"
	if stopped {
		outcome = "stopped"
	}
	recordExecution(ctx, q.ID, "finish", outcome, 0, time.Since(started), err)
	return stopped, err
}

func (c *conversationChat) runClaimed(ctx context.Context, q *conversationTurn) (bool, error) {
	if q.ConfirmOnly {
		return false, c.confirmResult(ctx, q)
	}
	if q.PendingResult != nil {
		err := c.commitResult(ctx, q, q.ResumeStartedAt, *q.PendingResult)
		return ctx.Err() != nil, err
	}
	if q.Sender != "" {
		guarded, release := c.svc.watchSender(ctx, c.id, q)
		defer release()
		ctx = guarded
		if ctx.Err() != nil && q.ResumeStartedAt.IsZero() {
			return true, c.retryTurnStore(ctx, q, func() error {
				return c.svc.StopClaimedTurn(c.id, q.ID, q.Claim)
			})
		}
	}
	if !q.ResumeStartedAt.IsZero() {
		return c.resumeTurn(ctx, q)
	}
	if q.RecoverInput {
		// Cancellation can win before the original worker saves the input.
		// A cancelled queue entry must never start a new operation.
		if q.CancelOnResume || ctx.Err() != nil {
			return true, c.settleLostTurn(ctx, q)
		}
		var state conversationapi.TurnState
		err := c.retryTurnStore(ctx, q, func() error {
			// A concurrent stop must not turn this read into a storage failure.
			states, err := c.svc.SavedTurnStates(context.WithoutCancel(ctx), c.id, []string{q.ID})
			state = states[q.ID]
			return err
		})
		if err != nil || state != conversationapi.TurnAbsent && state != conversationapi.TurnRecorded {
			return true, err
		}
	}
	if _, recorded := q.RecordedInput(); recorded {
		// Recovery can read an unfinished input just before the old worker
		// commits cancellation. Recheck after claiming the FIFO. From here
		// on, the old worker cannot pass the claim check in StopPreparingInput.
		var pending time.Time
		err := c.retryTurnStore(ctx, q, func() error {
			var err error
			pending, err = c.svc.UnfinishedTurnStart(c.id, q.ID)
			return err
		})
		if err != nil || pending.IsZero() {
			return true, err
		}
	}
	return c.executeReadyTurn(ctx, q)
}

func (c *conversationChat) executeReadyTurn(ctx context.Context, q *conversationTurn) (bool, error) {
	// Keep the dispatch identity on this execution's copy. Queue readers
	// can still be inspecting the original admission while the worker binds.
	working := *q
	q = &working
	// A predecessor can only recover the local context command. Keep using
	// the excerpt path until every worker understands native checkpoints.
	if q.Command.Name == chatcmd.Compact && !c.svc.legacyConversationWriters {
		return c.compactTurn(ctx, q, time.Now())
	}
	return conversationops.ExecuteTurn(ctx, q, conversationops.ExecutionSteps[conversationTurnPrep]{
		ContextCommand: c.executeContextCommand,
		SaveUser: func(q *conversationTurn, started time.Time) (conversationops.SavedTurn, error) {
			if saved, recorded := q.RecordedInput(); recorded {
				return saved, nil
			}
			var row conversationturn.SavedUser
			err := c.retryTurnStore(ctx, q, func() error {
				var err error
				row, err = c.svc.SaveUserMessage(c.id, userInput(q), started, c.svc.References.Pin)
				return err
			})
			if err == nil && row.TitleSourceID != "" {
				c.svc.workspaceChanged(row.TitleSourceID)
			}
			return conversationops.SavedTurn{ID: row.ID, ContextID: row.ContextID, References: row.References}, err
		},
		PreparationFailed: func(ctx context.Context, user conversationops.SavedTurn, started time.Time, err error) {
			_ = c.retryTurnStore(ctx, q, func() error {
				return c.svc.RecordPreparationFailure(ctx, c.id, user.ID, user.ContextID, started, err, agentloopmsg.StoredFailureText, q.Claim)
			})
		},
		Prepare: c.prepareTurn,
		BuildInput: func(q *conversationTurn, refs []chatref.Reference, prep conversationTurnPrep) conversationops.TurnInput {
			return c.svc.buildTurnInput(c.id, q, refs, prep)
		},
		BeginChanges: c.svc.beginWorkspaceChanges,
		RunAgent: func(ctx context.Context, prep conversationTurnPrep, in conversationops.TurnInput) conversationops.TurnOutput {
			if in.Err == nil && prep.row.ContextResetPending == messageapi.ContextRestore && prep.row.ContextResetTurnID != q.ID {
				in.Err = c.svc.ClaimRestoredContext(c.id, prep.row.ContextID, q.ID, q.Claim)
			}
			if in.Err == nil {
				ctx, in.Err = c.prepareDispatch(ctx, q, prep)
				if in.Err == nil {
					ctx = c.turnStream(ctx, q, 0, nil)
				}
			}
			out := c.runAgent(ctx, prep, in)
			out.NeedsResume = errors.Is(out.Err, gateway.ErrResumePending)
			return out
		},
		ResumeDispatched: c.resumeDispatched,
		SaveResult: func(_ string, started time.Time, prep conversationTurnPrep, in conversationops.TurnInput, out conversationops.TurnOutput) error {
			if errors.Is(out.Err, turnqueue.ErrQueueReplaced) {
				return out.Err
			}
			return c.saveResult(ctx, q, started, prep, in, out)
		},
	})
}

func (c *conversationChat) saveResult(ctx context.Context, q *conversationTurn, started time.Time, prep conversationTurnPrep, in conversationops.TurnInput, out conversationops.TurnOutput) error {
	result := conversationturn.TurnResult{
		Claim:     q.Claim,
		ContextID: prep.row.ContextID, Execution: prep.execution,
		Text: out.Text, Events: out.Events, Usage: out.Usage, ByModel: out.ByModel,
		Status: out.Status, ErrorText: out.ErrorText,
		Failed: out.Err != nil, ResetContext: in.ResetContext,
	}
	if q.Command.Name == chatcmd.Compact {
		result.Compaction, result.Events = compactOutcome(q.ID, out.Events)
		result.Text, result.ErrorText = "", ""
		return c.commitResult(ctx, q, started, result)
	}
	// Check both the user text and the expanded prompt. Only the selected
	// title needs to survive a failed commit in the turn checkpoint.
	c.mu.Lock()
	titles := c.reply.SessionTitles()
	c.mu.Unlock()
	names := conversationturn.TitleContext{Current: prep.row.Title, Text: userInput(q).TitleText(), Prompt: in.Prompt}
	if title := names.NativeTitle(titles); title != "" {
		result.SessionTitle, result.ChatID, result.ChatVersion = title, prep.row.ChatID, prep.row.ChatVersion
	}
	err := c.commitResult(ctx, q, started, result)
	if err == nil && result.SessionTitle != "" && prep.row.SourceSessionID != "" {
		c.svc.workspaceChanged(prep.row.SourceSessionID)
	}
	return err
}

// On the first unsuccessful write, keep the generated output in the active
// queue item. A successor can retry the same transaction with its own claim.
func (c *conversationChat) commitResult(ctx context.Context, q *conversationTurn, started time.Time, result conversationturn.TurnResult) error {
	result.Claim = q.Claim
	checkpointed := q.PendingResult != nil
	err := c.retryTurnStore(ctx, q, func() error {
		err := c.svc.SaveTurnResult(c.id, q.ID, started, result, c.svc.deliveredTurnFiles)
		if err == nil || retiredWorker(err) || checkpointed || ctx.Err() != nil {
			return err
		}
		saved := q.Dispatched()
		saved.ResumeStartedAt = started
		saved.PendingResult = &result
		if saveErr := c.sess.CheckpointActive(&saved); saveErr != nil {
			return errors.Join(err, saveErr)
		}
		checkpointed = true
		return err
	})
	recordDelivery(ctx, q.ID, "save", "saved", 0, err)
	if err != nil || q.WorkerGeneration == "" || gateway.FinalPosition(q.ID, result.Events) == 0 {
		return err
	}
	return c.confirmResult(ctx, q)
}

func (c *conversationChat) settleLostTurn(ctx context.Context, q *conversationTurn) error {
	return c.retryTurnStore(ctx, q, func() error {
		_, err := c.svc.SettleOwnedTurn(c.id, q.ID, q.Claim)
		return err
	})
}

// Retry only storage. If the payload remains unwritable, record a smaller
// terminal failure under the same claim before letting the FIFO advance.
// A database outage keeps the original work pending until storage returns.
func (c *conversationChat) retryTurnStore(ctx context.Context, q *conversationTurn, attempt func() error) error {
	const maxAttempts = 7
	delay, cancelled := 100*time.Millisecond, ctx.Done()
	for tries := 1; ; tries++ {
		if errors.Is(context.Cause(ctx), messageapi.ErrExecutionLost) {
			return turnqueue.ErrQueueReplaced
		}
		err := attempt()
		if err == nil || retiredWorker(err) {
			return err
		}
		if errors.Is(context.Cause(ctx), messageapi.ErrExecutionLost) {
			return turnqueue.ErrQueueReplaced
		}
		if tries >= maxAttempts || tries >= 2 && ctx.Err() != nil {
			failed := c.svc.FailTurnStorage(c.id, q.ID, q.Claim)
			if failed == nil {
				log.Ctx(ctx).Error().Err(err).Str("session_ref", apperr.DiagnosticRef(c.id)).Str("turn_id", q.ID).Msg("recorded turn storage failure")
				return i18n.NewError(conversationmsg.StatusTurnFailed, nil)
			}
			if retiredWorker(failed) {
				return failed
			}
			err = errors.Join(err, failed)
		}
		log.Ctx(ctx).Warn().Err(err).Str("session_ref", apperr.DiagnosticRef(c.id)).Str("turn_id", q.ID).Dur("retry", delay).Msg("retrying conversation turn storage")
		select {
		case <-time.After(delay):
		case <-cancelled:
			// Interrupt the backoff once. If the entire store is down, later
			// attempts must still observe the backoff.
			cancelled = nil
		}
		delay = min(5*time.Second, delay*2)
	}
}

func retiredWorker(err error) bool {
	if problem, ok := errors.AsType[*apperr.Error](err); ok && problem.Code == conversationcodes.SessionNotFound {
		return true
	}
	return errors.Is(err, turnqueue.ErrQueueReplaced) || errors.Is(err, gorm.ErrRecordNotFound)
}

// resumeDispatched switches the live queue to the same observation and
// cancellation protocol as a worker recovered after a controller restart.
func (c *conversationChat) resumeDispatched(ctx context.Context, q *conversationTurn, started time.Time) (bool, error) {
	observer := *q
	observer.ResumeStartedAt = started
	c.mu.Lock()
	observer.Execution = c.execution
	c.mu.Unlock()
	for {
		if errors.Is(context.Cause(ctx), messageapi.ErrExecutionLost) {
			return false, turnqueue.ErrQueueReplaced
		}
		err := c.sess.CheckpointActive(&observer)
		if !errors.Is(err, turnqueue.ErrPendingSave) {
			if err != nil && !errors.Is(err, context.Canceled) {
				return false, err
			}
			return c.resumeTurn(ctx, &observer)
		}
		time.Sleep(200 * time.Millisecond)
	}
}

// resumeTurn observes one durable operation on the existing bridge. It must
// never rebuild the prompt, write another input or configure a new provider.
func (c *conversationChat) resumeTurn(ctx context.Context, q *conversationTurn) (bool, error) {
	var disconnected time.Time
	for delay := 200 * time.Millisecond; ; delay = min(5*time.Second, delay*2) {
		if errors.Is(context.Cause(ctx), messageapi.ErrExecutionLost) {
			return false, turnqueue.ErrQueueReplaced
		}
		stopped, err := c.observeTurn(ctx, q)
		if !retryObservation(err) {
			return stopped, err
		}
		if observationExpired(&disconnected) {
			return false, messageapi.ErrExecutionLost
		}
		log.Ctx(ctx).Warn().Err(err).Str("session_ref", apperr.DiagnosticRef(c.id)).Dur("retry", delay).Msg("reconnecting to existing sandbox operation")
		// A cancellation whose acknowledgement was lost remains pending.
		// Reconnect without reusing the cancelled transport context.
		time.Sleep(delay)
	}
}

func retryObservation(err error) bool {
	return errors.Is(err, gateway.ErrResumePending) || errors.Is(err, gateway.ErrConnClosed) || errors.Is(err, context.DeadlineExceeded)
}

func (c *conversationChat) observeTurn(ctx context.Context, q *conversationTurn) (bool, error) {
	s := c.svc
	row, err := s.Load(c.id)
	if err != nil {
		if retiredWorker(err) {
			return true, err
		}
		return false, errors.Join(gateway.ErrResumePending, err)
	}
	epoch, err := s.runtime.PendingStore().ActiveEpoch(context.WithoutCancel(ctx), c.id, q.ID, q.Claim)
	if errors.Is(err, turnqueue.ErrQueueReplaced) {
		return true, err
	}
	if err != nil {
		return false, errors.Join(gateway.ErrResumePending, err)
	}
	recordExecution(ctx, q.ID, "observe", "resuming", epoch, 0, nil)
	ctx = gateway.WithExecution(ctx, q.ID, epoch)
	ctx = gateway.WithTurnOrigin(ctx, q.WorkerChatID, q.RuntimeBinding, q.WorkerGeneration)
	if row.Status != sessionstate.Running || row.ChatID == "" || row.SandboxID == 0 || s.env == nil {
		if q.WorkerGeneration != "" {
			return false, gateway.ErrResumePending
		}
		return true, c.settleLostTurn(ctx, q)
	}
	applied := *row
	applied.CurrentConfigurationID = row.AppliedConfigurationID
	applied.CurrentModelID = row.AppliedModelID
	applied.CurrentReasoningEffort = row.AppliedReasoningEffort
	applied.CurrentServiceTier = row.AppliedServiceTier
	execution := q.Execution
	if execution == nil {
		execution = s.turnExecutionSnapshot(&applied, q.ResumeStartedAt)
	} else {
		applied.CurrentConfigurationID = execution.ConfigurationID
	}
	prep := conversationTurnPrep{sandboxID: row.SandboxID, row: &applied, resumeID: q.ID, execution: execution}
	c.mu.Lock()
	c.sandboxID, c.execution = row.SandboxID, prep.execution
	c.mu.Unlock()
	in := conversationops.TurnInput{ResetContext: row.ContextResetPending != "" && row.ContextResetTurnID == q.ID}
	observing := ctx
	if errors.Is(context.Cause(ctx), messageapi.ErrExecutionLost) {
		return false, turnqueue.ErrQueueReplaced
	}
	if q.CancelOnResume || ctx.Err() != nil {
		observing = gateway.WithCancelOnResume(context.WithoutCancel(ctx))
	}
	observing, err = c.resumeStream(observing, q)
	if err != nil {
		return false, errors.Join(gateway.ErrResumePending, err)
	}
	out := c.runAgent(observing, prep, in)
	if errors.Is(context.Cause(ctx), messageapi.ErrExecutionLost) {
		return false, turnqueue.ErrQueueReplaced
	}
	if retryObservation(out.Err) {
		return false, out.Err
	}
	if errors.Is(out.Err, gateway.ErrTurnNotAdmitted) {
		return true, c.settleLostTurn(ctx, q)
	}
	// Reuse the original baseline only when the operation is terminal.
	if _, err := s.runtime.PendingStore().ActiveEpoch(context.WithoutCancel(ctx), c.id, q.ID, q.Claim); err != nil {
		if errors.Is(err, turnqueue.ErrQueueReplaced) {
			return false, err
		}
		return false, errors.Join(gateway.ErrResumePending, err)
	}
	if q.Command.Name != chatcmd.Compact {
		s.workspaceCapture(context.WithoutCancel(ctx), prep, false)(out.Err != nil)
	}
	if errors.Is(out.Err, gateway.ErrWorkerLost) {
		out.Status = messageapi.ConversationMessageStatusStopped
		out.ErrorText = i18n.Text(i18n.EN, agentloopmsg.StatusWorkerLost, nil)
	} else if errors.Is(out.Err, context.Canceled) && observing.Err() == nil {
		out.Status = messageapi.ConversationMessageStatusStopped
		out.ErrorText = i18n.Text(i18n.EN, agentloopmsg.StatusTurnStopped, nil)
	}
	if err = c.saveResult(ctx, q, q.ResumeStartedAt, prep, in, out); err != nil {
		return ctx.Err() != nil, err
	}
	return out.Status == messageapi.ConversationMessageStatusStopped, out.Err
}

// conversationTurnPrep is what preparing a turn settled: the running sandbox, the
// session row read after any concurrent switch, and the applied model.
type conversationTurnPrep struct {
	resumeID  string
	sandboxID uint
	row       *conversationapi.Session
	execution *messageapi.ChatExecution
}

// prepareTurn waits for the sandbox, applies the session's model and publishes
// the execution snapshot. stopped is meaningful only with an error.
func (c *conversationChat) prepareTurn(ctx context.Context, turnID string, started time.Time) (prep conversationTurnPrep, stopped bool, err error) {
	pctx, pcancel := context.WithTimeout(ctx, conversationPrepareTimeout)
	sandboxID, _, err := c.waitSandbox(pctx)
	pcancel()
	if err == nil && ctx.Err() != nil {
		err = ctx.Err()
	}
	if err != nil {
		return prep, false, err
	}
	c.mu.Lock()
	c.sandboxID = sandboxID
	c.mu.Unlock()

	for {
		prep, err = c.bindTurn(ctx, sandboxID, started)
		if !errors.Is(err, sandboxops.ErrChatSelectionChanged) || ctx.Err() != nil {
			break
		}
	}
	if err != nil {
		return prep, ctx.Err() != nil, err
	}
	c.mu.Lock()
	c.execution = prep.execution
	c.mu.Unlock()
	if prep.execution != nil {
		c.publishExecution(turnID, prep.execution)
	}
	return prep, false, nil
}

// bindTurn resolves the route at the admission boundary. A model change before
// binding can be re-read safely. After binding starts it applies next turn.
func (c *conversationChat) bindTurn(ctx context.Context, sandboxID uint, started time.Time) (conversationTurnPrep, error) {
	s := c.svc
	row, err := s.Load(c.id)
	if err != nil {
		return conversationTurnPrep{}, err
	}
	prep := conversationTurnPrep{sandboxID: sandboxID, row: row}
	prep.execution = s.newTurnExecution(ctx, row, started)
	return prep, s.backend.Bind(ctx, row, prep.execution)
}

func (s projectBackend) Bind(ctx context.Context, row *conversationapi.Session, execution *messageapi.ChatExecution) error {
	a, err := s.selection.Agent(row)
	if err != nil {
		return err
	}
	if execution == nil {
		return errors.New("no selected session model")
	}
	a.Capabilities, err = s.chatCapabilities(ctx, row, a.Capabilities)
	if err != nil {
		return err
	}
	effort := execution.ReasoningEffort
	sources, err := s.env.BindChat(ctx, conversationrecords.BindingFor(row), a, effort)
	if err != nil {
		return err
	}
	s.SaveOpeningEnvironment(row.ID, sources)
	return s.RememberAppliedRoute(row.ID, selection.ConfigurationID(row), selection.ModelID(row), effort, row.CurrentServiceTier)
}

func (s projectBackend) Run(ctx context.Context, _ uint, row *conversationapi.Session, prompt string, images []blob.PromptImage, execution *messageapi.ChatExecution, onEvent func(json.RawMessage)) (*tokens.TokenUsage, tokens.TokenUsageByModel, error) {
	return s.env.RunChat(ctx, conversationrecords.BindingFor(row), prompt, images, execution, onEvent)
}

func (c *conversationChat) runAgent(ctx context.Context, prep conversationTurnPrep, in conversationops.TurnInput) conversationops.TurnOutput {
	s := c.svc
	actions := c.actions(ctx, prep.resumeID != "")
	event := c.onAcp
	if actions != nil {
		c.stream.PrepareAcp(actions.prepare)
		defer c.stream.PrepareAcp(nil)
		event = func(raw json.RawMessage) { actions.observe(ctx, raw) }
	}
	chat := func(ctx context.Context, id uint, prompt string, images []blob.PromptImage) (*tokens.TokenUsage, tokens.TokenUsageByModel, error) {
		// Only in-process backends start immediately. The managed reader
		// reports readiness after acceptance, including after reattachment.
		if prep.resumeID == "" && !s.backend.CanResume() {
			c.setPhase(ConversationPhaseRunning, false)
		}
		if prep.resumeID != "" {
			a, err := s.selection.Agent(prep.row)
			if err != nil {
				return nil, nil, err
			}
			report, err := s.env.ResumeTurn(ctx, conversationrecords.BindingFor(prep.row), a, prep.resumeID, prep.execution, event)
			if report == nil {
				return nil, nil, err
			}
			// A stopped or failed operation may still have consumed tokens.
			s.usage.Report(ctx, *report)
			return report.Usage, report.ByModel, err
		}
		return s.backend.Run(ctx, id, prep.row, prompt, images, prep.execution, event)
	}
	out := conversationops.RunAgent(ctx, prep.sandboxID, in, conversationops.AgentSteps{
		Chat: chat,
		DrainReply: func() (string, []json.RawMessage) {
			c.mu.Lock()
			text, frames := strings.TrimSpace(c.reply.Text()), c.events.Frames()
			c.events = acpchunk.EventLog{}
			c.mu.Unlock()
			return text, frames
		},
		FailureText: func(err error) string { return agentloopmsg.StoredFailureText(i18n.EN, err) },
	})
	if retryObservation(out.Err) {
		c.setPhase(ConversationPhasePreparing, false)
	}
	actions.reconcile(ctx, prep, &out)
	return out
}
