package services

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/cocofhu/grasp/internal/artifact"
	"github.com/cocofhu/grasp/internal/chatcmd"
	"github.com/cocofhu/grasp/internal/chatsession"
	"github.com/cocofhu/grasp/internal/lang"
	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/prompts"
	sandbox "github.com/cocofhu/grasp/internal/sandboxgw"
	"github.com/cocofhu/grasp/internal/soloflow"
	"github.com/rs/zerolog/log"
	"gorm.io/gorm/clause"
)

func (c *soloChat) publish(event string, payload map[string]any) {
	keep := chatsession.KeepNone
	switch event {
	case chatsession.EventQueueState:
		c.mu.Lock()
		if busy, _ := payload["busy"].(bool); busy && c.phase != SoloPhaseIdle {
			payload["phase"] = string(c.phase)
			payload["userMsgId"] = c.turnID
			if c.execution != nil {
				payload["execution"] = c.execution
			}
		}
		sid := c.sandboxID
		c.mu.Unlock()
		if c.svc.sbx != nil && sid != 0 {
			payload["steerable"] = c.svc.sbx.SupportsSteer(sid)
		}
	case chatsession.EventTurnBegin:
		keep = chatsession.KeepBegin
	case chatsession.EventTurnDone, chatsession.EventError:
		c.mu.Lock()
		payload["userMsgId"] = c.turnID
		if c.execution != nil {
			payload["execution"] = c.execution
		}
		c.phase = SoloPhaseIdle
		c.sandboxID = 0
		c.mu.Unlock()
		keep = chatsession.KeepEnd
	}
	c.stream.Session(event, payload, keep)
}

func (c *soloChat) setPhase(phase SoloPhase) {
	c.mu.Lock()
	if phase == SoloPhaseIdle || c.phase == phase {
		c.mu.Unlock()
		return
	}
	c.phase = phase
	c.mu.Unlock()
	c.publishPhase()
}

// publishPhase sends the turn's phase, with the sandbox's steer capability
// once the turn has a sandbox.
func (c *soloChat) publishPhase() {
	c.mu.Lock()
	payload := map[string]any{"phase": string(c.phase)}
	sid := c.sandboxID
	c.mu.Unlock()
	if c.svc.sbx != nil && sid != 0 {
		payload["steerable"] = c.svc.sbx.SupportsSteer(sid)
	}
	c.stream.Session(string(SoloEventPhase), payload, chatsession.KeepAppend)
}

func (c *soloChat) onAcp(raw json.RawMessage) {
	c.mu.Lock()
	c.reply.Add(raw)
	c.events.Add(raw)
	c.mu.Unlock()
	c.stream.Acp(raw)
}

// waitSandbox blocks until the session's sandbox is running. A failed wake is
// retried: the provider may finish resuming after the gateway call timed out.
func (c *soloChat) waitSandbox(ctx context.Context) (uint, *models.SoloSession, error) {
	s := c.svc
	wakeFailures := 0
	for {
		row, err := s.load(c.id)
		if err != nil {
			return 0, nil, err
		}
		l := row.Language()
		switch row.Status {
		case models.SoloStatusClosed:
			return 0, nil, errors.New(prompts.Text(l, prompts.SoloSessionClosed, nil))
		case models.SoloStatusStopped, models.SoloStatusStopping:
			return 0, nil, errors.New(prompts.Text(l, prompts.SoloSessionStopped, nil))
		case models.SoloStatusError:
			if row.Error != "" {
				return 0, nil, errors.New(row.Error)
			}
			return 0, nil, errors.New(prompts.Text(l, prompts.SoloSandboxStartFailed, nil))
		case models.SoloStatusStarting, models.SoloStatusRunning:
		}
		if row.SandboxID != 0 {
			if row.Status == models.SoloStatusRunning && s.modelAlign == nil {
				if err := s.sbx.EnsureSoloRunning(ctx, row.SandboxID); err != nil {
					wakeFailures++
					if wakeFailures >= soloWakeAttempts || ctx.Err() != nil || errors.Is(err, sandbox.ErrPausePending) {
						return 0, nil, err
					}
					log.Warn().Err(err).Str("session", c.id).Int("attempt", wakeFailures).Msg("solo sandbox wake failed; retrying")
					select {
					case <-ctx.Done():
						return 0, nil, err
					case <-time.After(soloWakeRetryDelay):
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

// recordPreparationFailure leaves a reply even when the CLI never starts. The
// transcript renders failures on assistant rows, including after a reload.
func (c *soloChat) recordPreparationFailure(ctx context.Context, user soloflow.SavedTurn, started time.Time, err error) {
	turnID := user.ID
	status := models.SoloMessageStatusFailed
	if ctx.Err() != nil {
		status = models.SoloMessageStatusStopped
	}
	errText := failureText(c.svc.sessionLanguage(c.id), err)
	c.svc.db.Model(&models.SoloMessage{}).Where("id = ?", turnID).
		Updates(map[string]any{"status": status, "error": errText})
	reply := models.SoloMessage{
		ID: "reply:" + turnID, TurnID: turnID, SessionID: c.id, ContextID: user.ContextID, Role: models.SoloMessageRoleAssistant,
		Status: status, Error: errText, DurationMs: time.Since(started).Milliseconds(),
	}
	if perr := c.svc.db.Clauses(clause.OnConflict{Columns: []clause.Column{{Name: "id"}},
		DoUpdates: clause.AssignmentColumns([]string{"status", "error", "duration_ms", "turn_id"})}).Create(&reply).Error; perr != nil {
		log.Warn().Err(perr).Str("session", c.id).Msg("solo preparation failure persist failed")
	}
}

// execute runs one queued turn on the chatsession worker: save the user
// message, prepare the sandbox and model, build the prompt, call the Agent and
// save the result. The bool reports a turn stopped by its context.
func (c *soloChat) execute(ctx context.Context, q *soloTurn) (bool, error) {
	return soloflow.ExecuteTurn(ctx, q, soloflow.ExecutionSteps[soloTurnPrep]{
		ContextCommand: c.executeContextCommand,
		SaveUser: func(q *soloTurn, started time.Time) (soloflow.SavedTurn, error) {
			row, err := c.saveUserMessage(q, started)
			return soloflow.SavedTurn{ID: row.ID, ContextID: row.ContextID, References: row.References}, err
		},
		PreparationFailed: c.recordPreparationFailure,
		Prepare:           c.prepareTurn,
		BuildInput: func(q *soloTurn, refs []models.MessageReference, prep soloTurnPrep) soloflow.TurnInput {
			return c.svc.buildTurnInput(c.id, q, refs, prep)
		},
		BeginChanges: c.svc.beginWorkspaceChanges,
		RunAgent:     c.runAgent,
		SaveResult:   c.saveTurnResult,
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

// saveUserMessage persists the user row, pinning its references first.
func (c *soloChat) saveUserMessage(q *soloTurn, started time.Time) (models.SoloMessage, error) {
	s := c.svc
	row, err := s.load(c.id)
	if err != nil {
		return models.SoloMessage{}, err
	}
	userMsg := models.SoloMessage{ID: q.ID, SessionID: c.id, ContextID: row.ContextID, Role: models.SoloMessageRoleUser, Content: q.Text, Images: q.Images, Annotations: q.Annotations, PreviewShared: q.PreviewShared}
	if len(q.References) > 0 {
		userMsg.References = s.pinReferences(row, q.References)
	}
	if err := s.db.Create(&userMsg).Error; err != nil {
		return userMsg, err
	}
	s.db.Model(&models.SoloSession{}).Where("id = ?", c.id).Update("last_active_at", &started)
	return userMsg, nil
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
	row, err := s.load(c.id)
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
		if err := s.sbx.restartSoloAgent(ctx, sandboxID); err != nil {
			return prep, ctx.Err() != nil, prompts.NewError(prompts.StatusReopenFailed, prompts.Args{"Detail": err})
		}
	}
	prep.execution = s.turnExecutionSnapshot(row, sandboxID, started)
	c.mu.Lock()
	c.execution = prep.execution
	c.mu.Unlock()
	if prep.execution != nil {
		c.stream.Session(string(SoloEventExecution), map[string]any{"userMsgId": turnID, "execution": prep.execution}, chatsession.KeepAppend)
	}
	return prep, false, nil
}

// buildTurnInput renders the prompt: annotations, pinned references and, when
// the coding agent lost its own history, a context preamble of the dialogue.
func (s *SoloService) buildTurnInput(sessionID string, q *soloTurn, refs []models.MessageReference, prep soloTurnPrep) soloflow.TurnInput {
	row := prep.row
	l := row.Language()
	text := q.Text
	if q.Command.Name == chatcmd.Skill {
		text = q.Command.Prompt
	}
	prompt := text
	if len(q.Annotations) > 0 {
		prompt = models.RenderAnnotatedPrompt(l, text, q.Annotations)
	} else if prompt == "" && len(q.Images) > 0 {
		prompt = prompts.Text(l, prompts.SoloAttachmentsPrompt, nil)
	} else if prompt == "" && (q.Command.Name != chatcmd.Skill || len(refs) > 0) {
		prompt = prompts.Text(l, prompts.SoloReferencesPrompt, nil)
	}
	if block := s.renderReferenceBlock(l, refs); block != "" {
		prompt = block + "\n\n" + prompt
	}
	in := soloflow.TurnInput{Images: q.Images}
	if q.Command.Name == chatcmd.Skill {
		configRoot, err := s.skillConfigRoot(prep)
		if err != nil {
			in.Err = err
			return in
		}
		prompt = chatcmd.WithSkill(l, configRoot, q.Command.Skill, prompt)
	}
	// A recreated sandbox still uses the restart summary. A model switch only
	// restarts the coding agent, so it must not claim the sandbox or the
	// repository was rebuilt.
	var pre string
	in.UsedPreamble = row.ContextResetPending != ""
	if row.ContextResetPending == chatcmd.Compact || row.NeedsPreamble || prep.switched || row.ModelContextPending || row.ResumeContextPending || row.SessionContextPending {
		header := prompts.SoloModelHeader
		if row.NeedsPreamble {
			header = prompts.SoloRestartHeader
		} else if row.ResumeContextPending {
			header = prompts.SoloResumeHeader
		} else if row.ContextResetPending == chatcmd.Compact {
			header = prompts.SoloCompactHeader
		} else if row.SessionContextPending && !prep.switched && !row.ModelContextPending {
			header = prompts.SoloSessionResetHeader
		} else if prep.switched && !row.ModelContextPending && (row.CurrentReasoningEffort != row.AppliedReasoningEffort || row.CurrentServiceTier != row.AppliedServiceTier) && chatModelID(row) == appliedChatModelID(row) && chatConfigurationID(row) == appliedChatConfigurationID(row) {
			header = prompts.SoloSettingsHeader
		}
		var history []models.PromptImage
		pre, history, in.Err = s.contextPreambleChecked(l, sessionID, q.ID, prompts.Text(l, header, nil), row.ContextID, row.ContextResetPending == chatcmd.Compact)
		if len(history) > 0 {
			in.Images = append(slices.Clone(q.Images), history...)
		}
		if in.Err != nil {
			s.db.Model(&models.SoloMessage{}).Where("id = ?", q.ID).Updates(map[string]any{"status": models.SoloMessageStatusFailed, "error": failureText(l, in.Err)})
		}
		in.UsedPreamble = true
	}
	if pre != "" {
		prompt = pre + prompts.Text(l, prompts.SoloTurnLabel, nil) + prompt
	}
	in.Prompt = prompt
	return in
}

// runAgent sends the prompt (unless building it failed), collects the asks and
// streamed reply, and classifies how the turn ended.
func (c *soloChat) runAgent(ctx context.Context, prep soloTurnPrep, in soloflow.TurnInput) soloflow.TurnOutput {
	s := c.svc
	return soloflow.RunAgent(ctx, prep.sandboxID, in, soloflow.AgentSteps{
		AskRunID: s.soloAskRunID,
		TakeAsks: s.takeSoloAsks,
		Chat: func(ctx context.Context, id uint, prompt string, images []models.PromptImage) (*models.TokenUsage, models.TokenUsageByModel, error) {
			return s.chat.ChatWithTimeout(ctx, id, prompt, images, 0, prep.execution, c.onAcp)
		},
		DrainReply: func() (string, []json.RawMessage) {
			c.mu.Lock()
			text, frames := strings.TrimSpace(c.reply.Text()), c.events.Frames()
			c.events = soloEventLog{}
			c.mu.Unlock()
			return text, frames
		},
		Language:    func() lang.Tag { return prep.row.Language() },
		FailureText: func(err error) string { return failureText(prep.row.Language(), err) },
	})
}

// saveTurnResult persists the reply with its delivered files, settles the
// user row and session flags, and ledgers the usage.
func (c *soloChat) saveTurnResult(turnID string, started time.Time, prep soloTurnPrep, in soloflow.TurnInput, out soloflow.TurnOutput) {
	s := c.svc
	reply := models.SoloMessage{
		ID: "reply:" + turnID, TurnID: turnID, SessionID: c.id, ContextID: prep.row.ContextID, Role: models.SoloMessageRoleAssistant, Content: out.Text, Events: out.Events,
		Status: out.Status, Error: out.ErrorText, Usage: out.Usage, UsageByModel: out.ByModel,
		Questions: out.Questions, Forms: out.Forms,
		Execution:  prep.execution,
		DurationMs: time.Since(started).Milliseconds(),
	}
	deliveries, deliveryErr := artifact.SoloReads(s.db).SoloDeliveries(s.db.Statement.Context, c.id, turnID)
	if deliveryErr != nil {
		log.Warn().Err(deliveryErr).Msg("read delivered files")
	}
	for _, file := range deliveries {
		reply.Files = append(reply.Files, artifact.LegacyAttachment(file))
	}
	if out.Text != "" || len(out.Events) > 0 || out.Err != nil || len(reply.Files) > 0 || len(out.Questions) > 0 || len(out.Forms) > 0 {
		// Delivery owns the placeholder's files. A tool may finish between the
		// delivery query above and this upsert; never overwrite its attachments.
		if perr := s.db.Clauses(clause.OnConflict{Columns: []clause.Column{{Name: "id"}}, DoUpdates: clause.AssignmentColumns([]string{"content", "events", "questions", "forms", "status", "error", "usage", "usage_by_model", "execution", "duration_ms", "turn_id"})}).Create(&reply).Error; perr != nil {
			log.Warn().Err(perr).Str("session", c.id).Msg("solo reply persist failed")
		}
	}
	if out.Status != models.SoloMessageStatusOK {
		s.db.Model(&models.SoloMessage{}).Where("id = ?", turnID).Update("status", out.Status)
	}
	if in.UsedPreamble && out.Status == models.SoloMessageStatusOK {
		s.db.Model(&models.SoloSession{}).Where("id = ?", c.id).Updates(map[string]any{
			"needs_preamble": false, "model_context_pending": false, "resume_context_pending": false,
			"session_context_pending": false, "context_reset_pending": "",
		})
	}
	// A switch that failed on an earlier turn leaves model_notice set. Once a
	// later turn succeeds on the model that is already applied, the banner is
	// stale. A failure from this turn's own alignment never reaches here.
	if out.Status == models.SoloMessageStatusOK && prep.noticeBefore != "" {
		s.db.Model(&models.SoloSession{}).Where("id = ? AND model_notice = ?", c.id, prep.noticeBefore).Update("model_notice", "")
	}
	now := time.Now()
	s.db.Model(&models.SoloSession{}).Where("id = ?", c.id).Update("last_active_at", &now)
}
