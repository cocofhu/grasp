package services

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/cocofhu/grasp/internal/chatcmd"
	"github.com/cocofhu/grasp/internal/chatsession"
	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/sandbox"
	"github.com/cocofhu/grasp/internal/textutil"
	"github.com/rs/zerolog/log"
	"gorm.io/gorm/clause"
)

func (c *soloChat) publish(event string, payload map[string]any) {
	keep := chatsession.KeepNone
	switch event {
	case chatsession.EventQueueState:
		c.mu.Lock()
		if busy, _ := payload["busy"].(bool); busy && c.phase != "" {
			payload["phase"] = c.phase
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
		c.phase = ""
		c.sandboxID = 0
		c.mu.Unlock()
		keep = chatsession.KeepEnd
	}
	c.stream.Session(event, payload, keep)
}

func (c *soloChat) setPhase(phase string) {
	c.mu.Lock()
	if phase == "" || c.phase == phase {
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
	payload := map[string]any{"phase": c.phase}
	sid := c.sandboxID
	c.mu.Unlock()
	if c.svc.sbx != nil && sid != 0 {
		payload["steerable"] = c.svc.sbx.SupportsSteer(sid)
	}
	c.stream.Session(SoloEventPhase, payload, chatsession.KeepAppend)
}

func (c *soloChat) onAcp(raw json.RawMessage) {
	c.mu.Lock()
	c.reply.Add(raw)
	c.observeDiagnosticFrame(raw, time.Now())
	if len(c.events) < soloMaxEvents {
		c.events = append(c.events, append(json.RawMessage(nil), raw...))
	}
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
		switch row.Status {
		case models.SoloStatusClosed:
			return 0, nil, errors.New("会话已关闭")
		case models.SoloStatusStopped, models.SoloStatusStopping:
			return 0, nil, errors.New("会话已停止")
		case models.SoloStatusError:
			if row.Error != "" {
				return 0, nil, errors.New(row.Error)
			}
			return 0, nil, errors.New("沙箱启动失败")
		}
		if row.SandboxID != 0 {
			if row.Status == models.SoloStatusRunning && s.modelAlign == nil {
				if err := s.sbx.EnsureSoloRunning(ctx, row.SandboxID); err != nil {
					wakeFailures++
					if wakeFailures >= soloWakeAttempts || ctx.Err() != nil || errors.Is(err, sandbox.ErrPausePending) {
						return 0, nil, err
					}
					c.recordTurnDiagnostic(ctx, "sandbox.wake_retry", "retrying", row.SandboxID, "")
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
func (c *soloChat) recordPreparationFailure(ctx context.Context, user models.SoloMessage, started time.Time, err error) {
	turnID := user.ID
	status := "failed"
	if ctx.Err() != nil {
		status = "stopped"
	}
	errText := truncErr(err)
	c.svc.db.Model(&models.SoloMessage{}).Where("id = ?", turnID).
		Updates(map[string]any{"status": status, "error": errText})
	reply := models.SoloMessage{
		ID: "reply:" + turnID, TurnID: turnID, SessionID: c.id, ContextID: user.ContextID, Role: "assistant",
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
	started := time.Now()
	ctx = sandbox.WithDiagnosticRequestID(ctx, q.ID)
	c.recordTurnDiagnostic(ctx, "turn.started", "running", 0, "")
	if q.Command.ChangesContext() {
		err := c.executeContextCommand(ctx, q, started)
		if err != nil {
			if user, saveErr := c.saveUserMessage(q, started); saveErr == nil {
				c.recordPreparationFailure(ctx, user, started, err)
			}
		}
		return ctx.Err() != nil, err
	}
	userMsg, err := c.saveUserMessage(q, started)
	if err != nil {
		return false, err
	}
	c.recordTurnDiagnostic(ctx, "turn.sandbox_wait", "preparing", 0, "")
	prep, stopped, err := c.prepareTurn(ctx, q.ID, started)
	if err != nil {
		c.recordTurnDiagnostic(ctx, "turn.prepare_failed", "failed", prep.sandboxID, "")
		c.recordPreparationFailure(ctx, userMsg, started, err)
		return stopped, err
	}
	c.recordTurnDiagnostic(ctx, "turn.prepared", "running", prep.sandboxID, "")
	in := c.svc.buildTurnInput(c.id, q, userMsg.References, prep)
	in.diagnosticInput = userMsg.Content
	finishChanges := c.svc.beginWorkspaceChanges(ctx, prep, q.ID)
	if q.Command.Name == "" {
		ctx = sandbox.WithSoloChat(ctx)
	}
	out := c.runAgent(ctx, prep, in)
	finishChanges(out.err != nil || ctx.Err() != nil)
	c.saveTurnResult(q.ID, started, prep, in, out)
	c.mu.Lock()
	c.settling = nil
	c.mu.Unlock()
	c.recordTurnDiagnostic(ctx, "turn.finished", out.status, prep.sandboxID, "")
	if c.svc.sbx != nil {
		c.svc.sbx.scheduleDiagnostic(prep.sandboxID)
	}
	if out.err != nil {
		return ctx.Err() != nil, out.err
	}
	return false, nil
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

// soloTurnInput is the prompt for the Agent. err is a context preamble
// failure; the Agent is then not called and the turn fails.
type soloTurnInput struct {
	diagnosticInput string
	prompt          string
	images          []models.PromptImage
	usedPreamble    bool
	err             error
}

// soloTurnOutput is what the Agent call produced and how the turn ended.
type soloTurnOutput struct {
	diagnostic *models.SoloDiagnosticTurn
	text       string
	events     []json.RawMessage
	usage      *models.TokenUsage
	byModel    models.TokenUsageByModel
	questions  []models.ReactQuestion
	forms      []models.ReactForm
	status     string
	errText    string
	err        error
}

// saveUserMessage persists the user row, pinning its references first.
func (c *soloChat) saveUserMessage(q *soloTurn, started time.Time) (models.SoloMessage, error) {
	s := c.svc
	row, err := s.load(c.id)
	if err != nil {
		return models.SoloMessage{}, err
	}
	userMsg := models.SoloMessage{ID: q.ID, SessionID: c.id, ContextID: row.ContextID, Role: "user", Content: q.Text, Images: q.Images, Annotations: q.Annotations, PreviewShared: q.PreviewShared}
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

	prep = soloTurnPrep{sandboxID: sandboxID, row: row, noticeBefore: strings.TrimSpace(row.ModelNotice)}
	c.recordTurnDiagnostic(ctx, "model.align_started", "preparing", sandboxID, "")
	if prep.switched, err = s.alignSessionModel(ctx, c, sandboxID, row); err != nil {
		c.recordTurnDiagnostic(ctx, "model.align_failed", "failed", sandboxID, "")
		return prep, ctx.Err() != nil, err
	}
	c.recordTurnDiagnostic(ctx, "model.aligned", "ready", sandboxID, "")
	if prep.switched {
		// The switch reconnected the agent, which may steer differently.
		c.publishPhase()
	}
	if row.ContextResetPending != "" {
		if err := s.sbx.restartSoloAgent(ctx, sandboxID); err != nil {
			return prep, ctx.Err() != nil, fmt.Errorf("重开 Agent 会话失败，可重试：%w", err)
		}
	}
	prep.execution = s.turnExecutionSnapshot(row, sandboxID, started)
	c.mu.Lock()
	c.execution = prep.execution
	c.mu.Unlock()
	if prep.execution != nil {
		c.stream.Session(SoloEventExecution, map[string]any{"userMsgId": turnID, "execution": prep.execution}, chatsession.KeepAppend)
	}
	return prep, false, nil
}

// buildTurnInput renders the prompt: annotations, pinned references and, when
// the coding agent lost its own history, a context preamble of the dialogue.
func (s *SoloService) buildTurnInput(sessionID string, q *soloTurn, refs []models.MessageReference, prep soloTurnPrep) soloTurnInput {
	row := prep.row
	text := q.Text
	if q.Command.Name == chatcmd.Skill {
		text = q.Command.Prompt
	}
	prompt := text
	if len(q.Annotations) > 0 {
		prompt = models.RenderAnnotatedPrompt(text, q.Annotations)
	} else if prompt == "" && len(q.Images) > 0 {
		prompt = "（见附件）"
	} else if prompt == "" && (q.Command.Name != chatcmd.Skill || len(refs) > 0) {
		prompt = "（见引用）"
	}
	if block := s.renderReferenceBlock(refs); block != "" {
		prompt = block + "\n\n" + prompt
	}
	in := soloTurnInput{images: q.Images}
	if q.Command.Name == chatcmd.Skill {
		configRoot, err := s.skillConfigRoot(prep)
		if err != nil {
			in.err = err
			return in
		}
		prompt = chatcmd.WithSkill(configRoot, q.Command.Skill, prompt)
	}
	// A recreated sandbox still uses the restart summary. A model switch only
	// restarts the coding agent, so it must not claim the sandbox or the
	// repository was rebuilt.
	var pre string
	in.usedPreamble = row.ContextResetPending != ""
	if row.ContextResetPending == chatcmd.Compact || row.NeedsPreamble || prep.switched || row.ModelContextPending || row.ResumeContextPending || row.SessionContextPending {
		header := soloModelPreambleHeader
		if row.NeedsPreamble {
			header = soloRestartPreambleHeader
		} else if row.ResumeContextPending {
			header = soloResumePreambleHeader
		} else if row.ContextResetPending == chatcmd.Compact {
			header = soloCompactPreambleHeader
		} else if row.SessionContextPending && !prep.switched && !row.ModelContextPending {
			header = soloSessionResetPreambleHeader
		} else if prep.switched && !row.ModelContextPending && (row.CurrentReasoningEffort != row.AppliedReasoningEffort || row.CurrentServiceTier != row.AppliedServiceTier) && chatModelID(row) == appliedChatModelID(row) && chatConfigurationID(row) == appliedChatConfigurationID(row) {
			header = soloSettingsPreambleHeader
		}
		var history []models.PromptImage
		pre, history, in.err = s.contextPreambleChecked(sessionID, q.ID, header, row.ContextID, row.ContextResetPending == chatcmd.Compact)
		if len(history) > 0 {
			in.images = append(slices.Clone(q.Images), history...)
		}
		if in.err != nil {
			s.db.Model(&models.SoloMessage{}).Where("id = ?", q.ID).Updates(map[string]any{"status": "failed", "error": truncErr(in.err)})
		}
		in.usedPreamble = true
	}
	if pre != "" {
		prompt = pre + "\n\n用户本轮消息：\n" + prompt
	}
	in.prompt = prompt
	return in
}

// runAgent sends the prompt (unless building it failed), collects the asks and
// streamed reply, and classifies how the turn ended.
func (c *soloChat) runAgent(ctx context.Context, prep soloTurnPrep, in soloTurnInput) soloTurnOutput {
	s, sandboxID := c.svc, prep.sandboxID
	out := soloTurnOutput{err: in.err}
	askRunID := s.soloAskRunID(sandboxID)
	s.takeSoloAsks(askRunID)
	if out.err == nil {
		if mask, known := s.sbx.diagnosticRedactor(sandboxID); known {
			input := textutil.TruncateBytes(mask.Text(in.diagnosticInput), 64<<10, "…")
			c.mu.Lock()
			c.diagnostic.Input = input
			c.mu.Unlock()
		}
		c.recordTurnDiagnostic(ctx, "turn.agent_call", "running", sandboxID, "")
		ctx = sandbox.WithDiagnosticProbe(ctx, func(kind, opID string) {
			c.recordTurnDiagnostic(ctx, kind, "", sandboxID, opID)
			if kind == "agent.prompt_written" && s.sbx != nil {
				s.sbx.scheduleDiagnostic(sandboxID)
			}
		})
		out.usage, out.byModel, out.err = s.chat.ChatWithTimeout(ctx, sandboxID, in.prompt, in.images, 0, prep.execution, c.onAcp)
	}
	out.questions, out.forms = s.takeSoloAsks(askRunID)

	out.status = "ok"
	switch {
	case ctx.Err() != nil:
		// Stopped, or interrupted for a steer: partial output is kept, but the
		// turn did not finish.
		out.status, out.errText = "stopped", "已停止"
	case out.err != nil:
		out.status, out.errText = "failed", truncErr(out.err)
	}
	c.mu.Lock()
	out.text = strings.TrimSpace(c.reply.Text())
	out.events = c.events
	trace := cloneDiagnosticTurn(c.diagnostic)
	c.events = nil
	c.settling = &soloDiagnosticLive{
		TurnID: c.turnID, Phase: "settling", Status: out.status, SandboxID: sandboxID,
		Execution: prep.execution, Events: out.events, Trace: trace,
	}
	c.mu.Unlock()
	c.svc.diagnosticTurnContent(&trace, sandboxID, in.diagnosticInput, out.text, out.events)
	out.diagnostic = &trace
	c.mu.Lock()
	c.settling.Trace = trace
	c.mu.Unlock()
	return out
}

// saveTurnResult persists the reply with its delivered files, settles the
// user row and session flags, and ledgers the usage.
func (c *soloChat) saveTurnResult(turnID string, started time.Time, prep soloTurnPrep, in soloTurnInput, out soloTurnOutput) {
	s := c.svc
	reply := models.SoloMessage{
		ID: "reply:" + turnID, TurnID: turnID, SessionID: c.id, ContextID: prep.row.ContextID, Role: "assistant", Content: out.text, Events: out.events,
		Status: out.status, Error: out.errText, Usage: out.usage, UsageByModel: out.byModel,
		Questions: out.questions, Forms: out.forms,
		Execution:  prep.execution,
		Diagnostic: out.diagnostic,
		DurationMs: time.Since(started).Milliseconds(),
	}
	var deliveries []models.ArtifactDelivery
	if perr := s.db.Where("session_id = ? AND turn_id = ?", c.id, turnID).Order("created_at,id").Find(&deliveries).Error; perr != nil {
		log.Warn().Err(perr).Msg("read delivered files")
	}
	for _, file := range deliveries {
		reply.Files = append(reply.Files, file.ArtifactAttachment)
	}
	if out.text != "" || len(out.events) > 0 || out.err != nil || len(reply.Files) > 0 || len(out.questions) > 0 || len(out.forms) > 0 {
		// Delivery owns the placeholder's files. A tool may finish between the
		// delivery query above and this upsert; never overwrite its attachments.
		if perr := s.db.Clauses(clause.OnConflict{Columns: []clause.Column{{Name: "id"}}, DoUpdates: clause.AssignmentColumns([]string{"content", "events", "questions", "forms", "status", "error", "usage", "usage_by_model", "execution", "duration_ms", "turn_id", "diagnostic"})}).Create(&reply).Error; perr != nil {
			log.Warn().Err(perr).Str("session", c.id).Msg("solo reply persist failed")
		}
	}
	if out.status != "ok" {
		s.db.Model(&models.SoloMessage{}).Where("id = ?", turnID).Update("status", out.status)
	}
	if in.usedPreamble && out.status == "ok" {
		s.db.Model(&models.SoloSession{}).Where("id = ?", c.id).Updates(map[string]any{
			"needs_preamble": false, "model_context_pending": false, "resume_context_pending": false,
			"session_context_pending": false, "context_reset_pending": "",
		})
	}
	// A switch that failed on an earlier turn leaves model_notice set. Once a
	// later turn succeeds on the model that is already applied, the banner is
	// stale. A failure from this turn's own alignment never reaches here.
	if out.status == "ok" && prep.noticeBefore != "" {
		s.db.Model(&models.SoloSession{}).Where("id = ? AND model_notice = ?", c.id, prep.noticeBefore).Update("model_notice", "")
	}
	now := time.Now()
	s.db.Model(&models.SoloSession{}).Where("id = ?", c.id).Update("last_active_at", &now)
}

const (
	soloResumePreambleHeader       = "（系统提示）沙箱已从停止状态恢复，仓库、工作区和未提交的改动都已保留。请结合下面的对话记录继续：\n\n"
	soloSessionResetPreambleHeader = "（系统提示）编码工具没能接上原来的会话，已新开会话。仓库和工作区没有变化，已有改动都还在。请结合下面的对话记录继续：\n\n"
	soloRestartPreambleHeader      = "（系统提示）此会话的沙箱已重新创建，之前的 CLI 会话与未提交的改动已丢失，仓库已重新克隆。以下是此前的对话记录，供你恢复上下文：\n\n"
	soloCompactPreambleHeader      = "（系统提示）用户压缩了对话上下文。请结合以下要求与近期记录继续当前任务：\n\n"
	// A model switch restarts only the coding agent. This header must not say
	// the sandbox was recreated, the repository was cloned again, or uncommitted
	// work was lost.
	soloModelPreambleHeader    = "（系统提示）编码模型已更换。仓库和工作区没有重建，已有改动都还在。请接着下面的对话继续：\n\n"
	soloSettingsPreambleHeader = "（系统提示）模型设置已调整。仓库和工作区没有重建，已有改动都还在。请接着下面的对话继续：\n\n"
)
