package runtime

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/rs/zerolog/log"

	"github.com/cocofhu/grasp/internal/lang"
	"github.com/cocofhu/grasp/internal/mcp"
	"github.com/cocofhu/grasp/internal/mcp/structured"
	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/nodereg"
	"github.com/cocofhu/grasp/internal/prompts"
	sandbox "github.com/cocofhu/grasp/internal/sandboxgw"
)

// ReactOpen launches a sandbox and parks the clarify session without
// chatting: the first LLM turn is the user's first message, injected in
// ReactReply together with the opening contract.
func (c *acpProvider) ReactOpen(ctx context.Context, req NodeReq) (out ReactTurn) {
	defer c.drainCarriedUsage(reactKey(req), &out)
	c.resetNodeBudget(req)
	n := c.sandboxAttempts()
	for attempt := 1; ; attempt++ {
		c.host.ClearOutcome(req.RunID, req.NodeID)
		c.host.SetOutcomeAllowed(req.RunID, false)
		sb, acp, home, err := c.openSandbox(ctx, req)
		if err == nil {
			c.parkReactSession(req, sb, acp, home)
			notice, aligned, aerr := c.AlignChatRoute(ctx, req)
			if aerr != nil {
				return ReactTurn{SetupErr: aerr, Msg: prompts.Text(req.Language, prompts.TurnClarifyOpenFailed, prompts.Args{"Detail": aerr.Error()}), FailureKind: models.ReplyFailureClarifyOpen, ModelNotice: notice, RouteApplied: aligned}
			}
			return ReactTurn{ModelNotice: notice, RouteApplied: aligned}
		}
		if isRetryableSandboxErr(err) && attempt < n && ctx.Err() == nil {
			c.emitRetryNotice(req, attempt, n, err)
			if c.backoff(ctx, attempt) {
				continue
			}
		}
		return ReactTurn{SetupErr: err, Msg: prompts.Text(req.Language, prompts.TurnClarifyOpenFailed, prompts.Args{"Detail": err.Error()}), FailureKind: models.ReplyFailureClarifyOpen,
			Events: []models.AcpEvent{{Kind: models.AcpKindMessage, Text: "react open failed: " + err.Error()}}}
	}
}

// ReactResume opens a dialogue carried over from an interrupted visit: a fresh
// sandbox primed with the earlier Q&A, then parked for the next human reply.
func (c *acpProvider) ReactResume(ctx context.Context, req NodeReq, history []models.ReactMessage) (out ReactTurn) {
	req.UsagePhase = models.TokenLedgerPhaseInteractive
	defer c.drainCarriedUsage(reactKey(req), &out)
	c.resetNodeBudget(req)
	c.host.ClearOutcome(req.RunID, req.NodeID)
	c.host.SetOutcomeAllowed(req.RunID, false)
	if c.rehydrateReact(ctx, req, historyWithoutTrailingHuman(history)) != nil {
		return ReactTurn{}
	}
	err := fmt.Errorf("%w: resume dialogue", errSandboxSetup)
	return ReactTurn{SetupErr: err, Msg: prompts.Text(req.Language, prompts.TurnClarifyResumeFailed, nil), FailureKind: models.ReplyFailureClarifyOpen,
		Events: []models.AcpEvent{{Kind: models.AcpKindMessage, Text: "react resume failed"}}}
}

// rehydrateReact rebuilds a lost react session — server restart dropped the
// in-memory session, or its sandbox/ACP died during the human's think-time — in
// a fresh sandbox, re-priming the agent with the persisted Q&A transcript so it
// can continue coherently (its private reasoning is gone, but the visible
// dialogue is restored). Returns nil (sandbox cleaned up) when the rebuild
// itself fails, so the caller surfaces a retryable state rather than silently
// finishing the node with an empty deliverable.
func (c *acpProvider) rehydrateReact(ctx context.Context, req NodeReq, history []models.ReactMessage) *reactSession {
	history = models.ActiveChatContext(history).Messages
	if sess, found, err := c.restoreReactEnvironment(ctx, req, history); found {
		if err != nil {
			log.Warn().Err(err).Str("run", req.RunID).Msg("workflow environment recovery deferred")
		}
		return sess
	}
	n := c.sandboxAttempts()
	seeded := c.upstreamArtifacts(req)
	for attempt := 1; ; attempt++ {
		sb, acp, home, err := c.openSandbox(ctx, req)
		if err == nil {
			if req.Caps.Clarify() && !clarifyHasOpenedTurn(history) {
				_ = takeClarifyPending(c.host, req.RunID, req.NodeID)
				sess := c.parkReactSession(req, sb, acp, home)
				log.Info().Str("run", req.RunID).Str("node", req.NodeID).
					Msg("clarify session rehydrated without priming chat")
				return sess
			}
			chatCtx, cancel := c.turnCtx(ctx, req)
			_, err = c.handOff(chatCtx, acp, req, c.buildReactRehydratePrompt(req, seeded, history, sb), req.PromptImages)
			cancel()
			if err == nil {

				_ = takeClarifyPending(c.host, req.RunID, req.NodeID)
				sess := c.parkReactSession(req, sb, acp, home)
				log.Info().Str("run", req.RunID).Str("node", req.NodeID).
					Msg("react session rehydrated in a fresh sandbox")
				return sess
			}
			c.discardSandbox(ctx, req, sb, acp, home, nil)
			if !isRetryableSandboxErr(err) {
				log.Warn().Err(err).Str("node", req.NodeID).Msg("react rehydrate priming failed")
				return nil
			}
		}
		if isRetryableSandboxErr(err) && attempt < n && ctx.Err() == nil {
			c.emitRetryNotice(req, attempt, n, err)
			if c.backoff(ctx, attempt) {
				continue
			}
		}
		log.Warn().Err(err).Str("node", req.NodeID).Msg("react rehydrate failed")
		return nil
	}
}

// ReactReply advances the live dialogue. The clarification finishes when the
// agent raises no further questions (pending ask_question always pauses, even
// under force/max_rounds). Only then is the produces contract ensured (with
// re-prompting) and the sandbox torn down.
func (c *acpProvider) ReactReply(ctx context.Context, req NodeReq, history []models.ReactMessage, human string, images []models.PromptImage, force bool) (out ReactTurn) {
	dialogue := models.ActiveChatContext(history)
	history = dialogue.Messages
	req.UsagePhase = models.TokenLedgerPhaseInteractive
	started := time.Now()
	var chatOp string
	finishChanges := c.trackWorkspaceTurn(ctx, &req)
	defer func() { finishChanges(out.Err != nil || ctx.Err() != nil) }()
	defer func() {
		if out.OpID == "" && chatOp != "" {
			out.OpID = chatOp
		}
		c.drainCarriedUsage(reactKey(req), &out)
	}()
	key := reactKey(req)
	c.mu.Lock()
	sess := c.sessions[key]
	c.mu.Unlock()
	var recoveryErr error
	sess, recoveryErr = c.refreshParkedReact(ctx, req, sess, history)
	if recoveryErr != nil {
		return ReactTurn{Msg: prompts.Message(req.Language, recoveryErr), Err: recoveryErr}
	}

	if sess == nil || sess.acp == nil || !sess.acp.IsConnected() {
		sess = c.rebuildReactSession(ctx, req, sess, history)
		if sess == nil {

			return ReactTurn{Msg: prompts.Text(req.Language, prompts.TurnClarifySessionLost, nil), FailureKind: models.ReplyFailureClarifySessionLost, Err: errClarifyRebuildFailed}
		}
	}

	req.workspaceTurn.capture(ctx, sess.sb)
	notice, aligned, lost, aerr := c.alignParkedRoute(ctx, req)
	if lost {
		sess = c.rebuildReactSession(ctx, req, sess, history)
		if sess == nil {
			return ReactTurn{Msg: prompts.Text(req.Language, prompts.TurnClarifySessionLost, nil), FailureKind: models.ReplyFailureClarifySessionLost, Err: errClarifyRebuildFailed}
		}
		notice, aligned, _, aerr = c.alignParkedRoute(ctx, req)
	}
	defer func() {
		finishChatTurn(&out, sess.acp, started)
		if len(notice) != 0 {
			out.ModelNotice = notice
		}
		if aligned {
			out.RouteApplied = true
		}
	}()
	if aerr != nil {
		return ReactTurn{Msg: prompts.Text(req.Language, prompts.TurnModelSwitchFailed, prompts.Args{"Detail": aerr.Error()}), Err: aerr, ModelNotice: notice, RouteApplied: aligned}
	}
	chatCtx, cancel := c.turnCtx(ctx, req)
	defer cancel()
	if _, err := c.handOffLostContext(chatCtx, req, sess, dialogue); err != nil {
		return ReactTurn{Msg: prompts.Text(req.Language, prompts.TurnModelHandoffFailed, prompts.Args{"Detail": err.Error()}), Err: err}
	}
	human, skillErr := c.skillPrompt(req, sess.sb, sess.home, human)
	if skillErr != nil {
		return ReactTurn{Msg: skillErr.Error(), Err: skillErr}
	}
	// Confirm (force) exposes node_complete before the confirm turn so
	// tools/list includes it and tools/call can succeed; the dialogue hides it.
	if req.Caps.Clarify() {
		c.host.SetOutcomeAllowed(req.RunID, force)
	}
	prompt := human
	chatImages := images
	if dialogue.Pending != "" {
		if err := sess.acp.RestartChatContext(chatCtx); err != nil {
			return ReactTurn{Msg: err.Error(), Err: err}
		}
		dialogue.Messages = historyWithoutTrailingHuman(history)
		prompt = workflowContextPrompt(req.Language, c.buildReactOpenPrompt(req, c.upstreamArtifacts(req), sess.sb), dialogue, strings.TrimRight(human, "\n"))
		chatImages = mergePromptImages(req.PromptImages, images)
		if force {
			prompt = c.reactConfirmPrefix(req) + "\n\n" + prompt
		}
	} else if clarifyInjectOpenPrompt(req, history) {
		prompt = c.buildReactOpenPrompt(req, c.upstreamArtifacts(req), sess.sb) + prompts.Text(req.Language, prompts.RuntimeUserMessage, nil) + strings.TrimRight(human, "\n")
		chatImages = mergePromptImages(req.PromptImages, images)
		if force {
			prompt = c.reactConfirmPrefix(req) + "\n\n" + prompt
		}
	} else if force {
		// Human confirmed: reconcile products against the transcript and call
		// node_complete. When the required products are already settled, the
		// prefix also tells the agent a no-op rewrite is unnecessary.
		prompt = c.reactConfirmPrefix(req) + "\n\n" + strings.TrimRight(human, "\n")
	}
	if extra := liveVariantPromptExtras(req, human); extra != "" {
		prompt = extra + "\n" + prompt
	}
	var res *sandbox.ChatResult
	var err error
	restarted := false
	for {
		res, err = c.streamChat(chatCtx, sess.acp, req, prompt, chatImages)
		if res != nil && res.OpID != "" {
			chatOp = res.OpID
		}
		if restarted || !isPoisonedResumeFailure(res, err) {
			break
		}
		restarted = true
		log.Warn().Str("run", req.RunID).Str("node", req.NodeID).
			Msg("clarify resume stuck on provider error; restarting agent in the same sandbox")
		if rerr := c.reopenPoisonedReact(chatCtx, req, &sess, history); rerr != nil {
			log.Warn().Err(rerr).Str("run", req.RunID).Str("node", req.NodeID).
				Msg("clarify resume restart failed")
			break
		}
	}
	if err != nil {
		log.Warn().Err(err).Str("run", req.RunID).Str("node", req.NodeID).
			Msg("react reply chat failed")
		return ReactTurn{
			Msg: prompts.Text(req.Language, prompts.TurnClarifyReplyFailed, prompts.Args{"Detail": err.Error()}), Err: err, FailureKind: models.ReplyFailureClarifyReply,
			Events: []models.AcpEvent{{
				Kind: models.AcpKindMessage, Text: "react reply chat failed: " + err.Error(),
			}},
			Interrupted: isTurnTimeoutErr(err),
		}
	}
	var usage *models.TokenUsage
	var usageByModel models.TokenUsageByModel
	var events []models.AcpEvent
	absorbChat(&usage, &usageByModel, &events, res)
	narration := res.Narration
	handoffs := handoffNarrations(res)
	withHandoffs := func(t ReactTurn) ReactTurn {
		t.Handoffs = handoffs
		return t
	}

	pending := takeClarifyPending(c.host, req.RunID, req.NodeID)

	if pending.any() {
		return withHandoffs(ReactTurn{Msg: narration, Questions: pending.Questions, Forms: pending.Forms, Events: events, Usage: usage, UsageByModel: usageByModel})
	}

	// Provider failed after prompt_done (quota / 4xx): surface the real error
	// on the failure card and keep the dialogue open for Retry.
	if fail := chatFailure(res); fail != "" {
		msg := withFailureBanner(narration, prompts.Text(req.Language, prompts.TurnClarifyReplyFailed, prompts.Args{"Detail": fail}))
		c.host.ClearOutcome(req.RunID, req.NodeID)
		events = c.snapshotEvents(ctx, req.Language, sess.sb, events)
		events = append(events, models.AcpEvent{Kind: models.AcpKindMessage, Text: "react reply chat failed: " + fail})
		return withHandoffs(ReactTurn{Msg: msg, Done: false, Err: errors.New(fail), Events: events, Usage: usage, UsageByModel: usageByModel,
			Interrupted: res.Interrupted, FailureKind: models.ReplyFailureClarifyReply})
	}

	if !force {
		// Empty narration with no questions: keep the dialogue open as an empty
		// failure — do not Done / finishReact / node-failed.
		if strings.TrimSpace(narration) == "" {
			c.host.ClearOutcome(req.RunID, req.NodeID)
			events = c.snapshotEvents(ctx, req.Language, sess.sb, events)
			return withHandoffs(ReactTurn{Msg: narration, Done: false, Events: events, Usage: usage, UsageByModel: usageByModel})
		}
		if gq, msg, ge, gu, gum, ok := c.enforceOpenQuestionsGate(ctx, req, sess); ok {
			events = append(events, ge...)
			usage = models.AddTokenUsage(usage, gu)
			usageByModel = models.AddTokenUsageByModel(usageByModel, gum)
			if strings.TrimSpace(msg) == "" {
				msg = narration
			}
			return withHandoffs(ReactTurn{Msg: msg, Questions: gq, Events: events, Usage: usage, UsageByModel: usageByModel})
		} else if gu != nil || gum != nil {
			events = append(events, ge...)
			usage = models.AddTokenUsage(usage, gu)
			usageByModel = models.AddTokenUsageByModel(usageByModel, gum)
		}
		if req.Caps.WritesSchema(models.SchemaPreflight) {
			if gp, msg, ge, gu, gum, ok := c.enforcePreflightGate(ctx, req, sess); ok {
				events = append(events, ge...)
				usage = models.AddTokenUsage(usage, gu)
				usageByModel = models.AddTokenUsageByModel(usageByModel, gum)
				if strings.TrimSpace(msg) == "" {
					msg = narration
				}
				return withHandoffs(ReactTurn{Msg: msg, Questions: gp.Questions, Forms: gp.Forms, Events: events, Usage: usage, UsageByModel: usageByModel})
			} else if gu != nil || gum != nil {
				events = append(events, ge...)
				usage = models.AddTokenUsage(usage, gu)
				usageByModel = models.AddTokenUsageByModel(usageByModel, gum)
			}
		}
		// The dialogue only ends when the human confirms.
		c.host.ClearOutcome(req.RunID, req.NodeID)
		events = c.snapshotEvents(ctx, req.Language, sess.sb, events)
		return withHandoffs(ReactTurn{Msg: narration, Done: false, Events: events, Usage: usage, UsageByModel: usageByModel})
	}
	done := c.finishReact(ctx, req, key, sess, narration, history, events, usage, usageByModel)
	return withHandoffs(done)
}

// ReviseInPlace sends one review turn to the parked session and keeps it alive.
// Unlike ReactReply it never finishes/closes the node: it streams the human's
// annotated instruction, then re-prompts the agent to persist its structured
// product (best-effort, same as the finish path) so the store reflects the
// edit, and returns a non-Done turn. Used by both the node-inline review "send
// (keep editing)" and the approval-gate ReAct reject (against the upstream
// producer's parked session). A dead/lost session is rebuilt from the
// transcript, mirroring ReactReply.
func (c *acpProvider) ReviseInPlace(ctx context.Context, req NodeReq, history []models.ReactMessage, human string, images []models.PromptImage) (out ReactTurn) {
	dialogue := models.ActiveChatContext(history)
	history = dialogue.Messages
	started := time.Now()
	var chatOp string
	finishChanges := c.trackWorkspaceTurn(ctx, &req)
	defer func() { finishChanges(out.Err != nil || ctx.Err() != nil) }()
	defer func() {
		if out.OpID == "" && chatOp != "" {
			out.OpID = chatOp
		}
		c.drainCarriedUsage(reactKey(req), &out)
	}()
	key := reactKey(req)
	c.mu.Lock()
	sess := c.sessions[key]
	c.mu.Unlock()
	var recoveryErr error
	sess, recoveryErr = c.refreshParkedReact(ctx, req, sess, history)
	if recoveryErr != nil {
		return ReactTurn{Msg: prompts.Message(req.Language, recoveryErr), Err: recoveryErr}
	}
	rehydrated := false
	reviseRebuildFailed := func() ReactTurn {
		err := prompts.NewError(prompts.RuntimeReviewRebuildFailed, nil)
		log.Warn().Err(err).Str("run", req.RunID).Str("node", req.NodeID).Msg("review revise rehydrate failed")
		return ReactTurn{Msg: "(" + prompts.Message(req.Language, err) + ")", Done: false, Err: err, FailureKind: models.ReplyFailureReviewEdit}
	}
	if sess == nil || sess.acp == nil || !sess.acp.IsConnected() {
		sess = c.rebuildReactSession(ctx, req, sess, history)
		if sess == nil {
			return reviseRebuildFailed()
		}
		rehydrated = true
	}
	req.workspaceTurn.capture(ctx, sess.sb)
	notice, aligned, lost, aerr := c.alignParkedRoute(ctx, req)
	if lost {
		sess = c.rebuildReactSession(ctx, req, sess, history)
		if sess == nil {
			return reviseRebuildFailed()
		}
		rehydrated = true
		notice, aligned, _, aerr = c.alignParkedRoute(ctx, req)
	}
	defer func() {
		finishChatTurn(&out, sess.acp, started)
		if len(notice) != 0 {
			out.ModelNotice = notice
		}
		if aligned {
			out.RouteApplied = true
		}
	}()
	if aerr != nil {
		return ReactTurn{Msg: prompts.Text(req.Language, prompts.TurnModelSwitchFailed, prompts.Args{"Detail": aerr.Error()}), Err: aerr, ModelNotice: notice, RouteApplied: aligned}
	}
	chatCtx, cancel := c.turnCtx(ctx, req)
	defer cancel()
	handed, herr := c.handOffLostContext(chatCtx, req, sess, dialogue)
	if herr != nil {
		return ReactTurn{Msg: prompts.Text(req.Language, prompts.TurnModelHandoffFailed, prompts.Args{"Detail": herr.Error()}), Err: herr}
	}
	rehydrated = rehydrated || handed
	human, skillErr := c.skillPrompt(req, sess.sb, sess.home, human)
	if skillErr != nil {
		return ReactTurn{Msg: skillErr.Error(), Err: skillErr}
	}
	prompt := reviewTurnPrompt(req, history, human, rehydrated)
	if dialogue.Pending != "" {
		if err := sess.acp.RestartChatContext(chatCtx); err != nil {
			return ReactTurn{Msg: err.Error(), Err: err}
		}
		dialogue.Messages = historyWithoutTrailingHuman(history)
		prompt = workflowContextPrompt(req.Language, c.buildAgentPrompt(req, c.upstreamArtifacts(req), sess.sb)+reviewCapabilityExtras(req), dialogue, human)
	}
	// A revise turn may edit code without writing a product; only a
	// node_complete made during or after it reflects the edit.
	c.host.NoteNodeChange(req.RunID, req.NodeID)
	var res *sandbox.ChatResult
	var err error
	restarted := false
	for {
		res, err = c.streamChat(chatCtx, sess.acp, req, prompt, images)
		if res != nil && res.OpID != "" {
			chatOp = res.OpID
		}
		if restarted || !isPoisonedResumeFailure(res, err) {
			break
		}
		restarted = true
		log.Warn().Str("run", req.RunID).Str("node", req.NodeID).
			Msg("review resume stuck on provider error; restarting agent in the same sandbox")
		if rerr := c.reopenPoisonedReact(chatCtx, req, &sess, history); rerr != nil {
			log.Warn().Err(rerr).Str("run", req.RunID).Str("node", req.NodeID).
				Msg("review resume restart failed")
			break
		}
		rehydrated = true
		prompt = reviewTurnPrompt(req, history, human, true)
	}
	if err != nil {
		log.Warn().Err(err).Str("run", req.RunID).Str("node", req.NodeID).Msg("review revise chat failed")
		return ReactTurn{Msg: prompts.Text(req.Language, prompts.TurnReviewEditFailed, prompts.Args{"Detail": err.Error()}), Err: err, FailureKind: models.ReplyFailureReviewEdit,
			Events: []models.AcpEvent{{Kind: models.AcpKindMessage, Text: "review revise chat failed: " + err.Error()}}}
	}
	var usage *models.TokenUsage
	var usageByModel models.TokenUsageByModel
	var events []models.AcpEvent
	absorbChat(&usage, &usageByModel, &events, res)
	handoffs := handoffNarrations(res)

	_ = takeClarifyPending(c.host, req.RunID, req.NodeID)

	if fail := chatFailure(res); fail != "" {
		msg := withFailureBanner(res.Narration, prompts.Text(req.Language, prompts.TurnReviewEditFailed, prompts.Args{"Detail": fail}))
		events = append(events, models.AcpEvent{Kind: models.AcpKindMessage, Text: "review revise chat failed: " + fail})
		return ReactTurn{Msg: msg, Done: false, Err: errors.New(fail), FailureKind: models.ReplyFailureReviewEdit, Events: events, Usage: usage, UsageByModel: usageByModel, Handoffs: handoffs}
	}

	if _, serr := c.ensureRequiredProducts(ctx, req, sess.acp, &events, &usage, &usageByModel); serr != nil {
		log.Warn().Err(serr).Str("node", req.NodeID).Msg("review revise ensure product failed")
	}
	events = c.snapshotEvents(ctx, req.Language, sess.sb, events)
	return ReactTurn{Msg: res.Narration, Done: false, Events: events, Usage: usage, UsageByModel: usageByModel, Handoffs: handoffs}
}

// reviewTurnPrompt prefixes a review turn with its Live contract (Live turns
// only) and, on the first review turn or after a rehydrate lost the agent
// context, the review-phase capability note.
func reviewTurnPrompt(req NodeReq, history []models.ReactMessage, human string, rehydrated bool) string {
	if !req.Caps.ReviewEnabled() {
		return human
	}
	prompt := human
	if extra := liveVariantPromptExtras(req, human); extra != "" {
		prompt = extra + "\n" + prompt
	}
	if rehydrated || humanTurnCount(history) <= 1 {
		prompt = strings.TrimSpace(reviewCapabilityExtras(req)) + prompts.Text(req.Language, prompts.RuntimeUserMessage, nil) + prompt
	}
	return prompt
}

func humanTurnCount(history []models.ReactMessage) int {
	n := 0
	for _, m := range history {
		if m.Role == models.ReactMessageRoleHuman {
			n++
		}
	}
	return n
}

// HasLiveSession reports whether a parked review session is held for the node.
func (c *acpProvider) HasLiveSession(runID, nodeID string) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	sess := c.sessions[runID+"|"+nodeID]
	return sess != nil && sess.acp != nil && sess.acp.IsConnected()
}

// RetireSession closes and retires the parked session for the node, if any.
func (c *acpProvider) RetireSession(runID, nodeID string) {
	c.closeSession(runID + "|" + nodeID)
}

// CancelSessionTurn aborts the in-flight ACP turn on a parked review session
// without retiring it. Bridge {op:cancel} also clears the sandbox PromptQueue
// (dual-layer sync with the platform review FIFO).
func (c *acpProvider) CancelSessionTurn(runID, nodeID string) {
	c.mu.Lock()
	sess := c.sessions[runID+"|"+nodeID]
	c.mu.Unlock()
	if sess != nil && sess.acp != nil {
		_ = sess.acp.Cancel()
	}
}

// SteerSessionTurn delivers input into the in-flight turn of the node's parked
// session (lane "") or of one visitor lane.
func (c *acpProvider) SteerSessionTurn(ctx context.Context, runID, nodeID, lane, text string, images []models.PromptImage) (sandbox.SteerStatus, error) {
	var acp *sandbox.ACPClient
	c.mu.Lock()
	if lane == "" {
		if sess := c.sessions[runID+"|"+nodeID]; sess != nil {
			acp = sess.acp
		}
	} else if vl := c.visitors[visitorKey(runID, nodeID, lane)]; vl != nil {
		acp = vl.acp
	}
	c.mu.Unlock()
	if acp == nil {
		return sandbox.SteerNoTurn, nil
	}
	return acp.Steer(ctx, text, images)
}

// abortTurnWait bounds how long AbortSessionTurn waits for the bridge.
var abortTurnWait = 20 * time.Second

func (c *acpProvider) liveACP(runID, nodeID string) *sandbox.ACPClient {
	c.mu.Lock()
	sess := c.sessions[runID+"|"+nodeID]
	c.mu.Unlock()
	if sess == nil || sess.acp == nil || !sess.acp.IsConnected() {
		return nil
	}
	return sess.acp
}

// SessionBridgeState reports the bridge's mirrored queue_state for a parked
// session. A chat in flight on the client counts as busy, and its op is
// written back when the bridge is still echoing the previous turn.
func (c *acpProvider) SessionBridgeState(runID, nodeID string) (BridgeStatus, bool) {
	a := c.liveACP(runID, nodeID)
	if a == nil {
		return BridgeStatus{}, false
	}
	return ClientBridgeStatus(a)
}

// VisitorSessionBridgeState reports the bridge view for one share-link lane.
func (c *acpProvider) VisitorSessionBridgeState(runID, nodeID, lane string) (BridgeStatus, bool) {
	c.mu.Lock()
	vl := c.visitors[visitorKey(runID, nodeID, lane)]
	c.mu.Unlock()
	if vl == nil || vl.acp == nil {
		return BridgeStatus{}, false
	}
	return ClientBridgeStatus(vl.acp)
}

// ClientBridgeStatus is the bridge view for one live ACP client. BridgeState
// clears a lagging echo of lastDone before the caller sees it; a turn this
// client has already entered (turnOpID set) must stay busy, and the current
// op is written back when the bridge op is empty or still that lastDone.
func ClientBridgeStatus(a *sandbox.ACPClient) (BridgeStatus, bool) {
	if a == nil || !a.IsConnected() {
		return BridgeStatus{}, false
	}
	st := a.BridgeState()
	st.Steerable = a.SupportsSteer()
	op := strings.TrimSpace(a.InFlightOpID())
	if op == "" {
		return st, true
	}
	st.Busy = true
	st.InFlightOpID = op
	running := strings.TrimSpace(st.RunningOpID)
	done := strings.TrimSpace(st.LastDoneOpID)
	if running == "" || running == done {
		st.RunningOpID = op
	}
	return st, true
}

// AbortSessionTurn cancels whatever turn the parked session's bridge runs.
func (c *acpProvider) AbortSessionTurn(runID, nodeID string) bool {
	a := c.liveACP(runID, nodeID)
	if a == nil {
		return true
	}
	ok := a.AbortRunning(abortTurnWait)
	log.Info().Str("run", runID).Str("node", nodeID).Bool("acked", ok).Msg("abort sandbox turn")
	return ok
}

// reactConfirmPrefix is the confirm-turn instruction prepended to the human
// message; when the required products are already settled it also appends
// the skip-rewrite note.
func (c *acpProvider) reactConfirmPrefix(req NodeReq) string {
	l := req.Language
	out := prompts.Text(l, prompts.ContractClarifyConfirm, nil) + requiredProductsLine(l, req.Caps)
	if c.clarifyProductsSettled(req) {
		out += prompts.Text(l, prompts.ContractClarifyConfirmReady, nil)
	}
	return out + downstreamHandoffText(l, req.Downstream)
}

// requiredProductsLine names the tools that write the Agent's required
// products, so the confirm turn knows exactly what to reconcile.
func requiredProductsLine(l lang.Tag, caps *models.AgentCapabilities) string {
	var tools []string
	for _, s := range nodereg.RequiredSchemas(caps, "") {
		tool := s.SetTool
		if tool == "" {
			tool = "write_artifact"
		}
		tools = append(tools, "`"+tool+"`("+s.ArtifactName+")")
	}
	if len(tools) == 0 {
		return ""
	}
	return prompts.Text(l, prompts.RuntimeRequiredProducts, prompts.Args{"Tools": strings.Join(tools, prompts.Text(l, prompts.CommonListSeparator, nil))})
}

// clarifyProductsSettled reports whether the store already holds every
// required product written by this node, with no open questions left and
// work_kind / root_cause consistent. Any doubt returns false so the confirm
// prompt keeps the full "补齐或修正" wording.
func (c *acpProvider) clarifyProductsSettled(req NodeReq) bool {
	if c == nil || c.host == nil || req.Caps == nil {
		return false
	}
	workKind := ""
	if req.Caps.WritesSchema(models.SchemaClarifiedRequirement) {
		cr, err := c.host.ReadArtifact(req.RunID, req.Token, mcp.ClarifiedRequirementArtifactName)
		if err != nil || !json.Valid([]byte(cr)) || len(mcp.ClarifiedOpenQuestions(cr)) > 0 {
			return false
		}
		workKind = string(mcp.ClarifiedWorkKind(cr))
	}
	for _, s := range nodereg.RequiredSchemas(req.Caps, workKind) {
		if !artifactOwnedByNode(c.host, req.RunID, req.Token, req.NodeID, s.ArtifactName) {
			return false
		}
	}
	if !req.Caps.WritesSchema(models.SchemaRootCause) {
		return true
	}
	switch workKind {
	case "":
		return false
	case string(structured.WorkKindBug):
		raw, err := c.host.ReadArtifact(req.RunID, req.Token, mcp.RootCauseArtifactName)
		return err == nil && parseRootCauseJSON(raw) == nil
	default:
		return !artifactPresent(c.host, req.RunID, req.Token, mcp.RootCauseArtifactName)
	}
}

// enforceOpenQuestionsGate implements the clarification gate: when the agent
// tries to finish (raised no ask_question this turn) but its clarified
// requirement still lists unresolved open_questions, re-prompt it (same session)
// to surface those as ask_question so the user resolves every one. Returns the
// freshly raised questions, the wrap-up narration, the turn's events, and ok=true
// when the gate held (i.e. new questions were raised and the node must keep
// clarifying). ok=false lets the caller finish normally: no artifact yet, no
// open questions, or the agent declined to ask again (avoids an infinite loop).
func (c *acpProvider) enforceOpenQuestionsGate(ctx context.Context, req NodeReq, sess *reactSession) ([]models.ReactQuestion, string, []models.AcpEvent, *models.TokenUsage, models.TokenUsageByModel, bool) {
	content, err := c.host.ReadArtifact(req.RunID, req.Token, mcp.ClarifiedRequirementArtifactName)
	if err != nil {
		return nil, "", nil, nil, nil, false
	}
	if !json.Valid([]byte(content)) {
		log.Warn().Str("run", req.RunID).Str("node", req.NodeID).
			Msg("react open-questions gate: clarified requirement unparseable; skipping")
		return nil, "", nil, nil, nil, false
	}
	open := mcp.ClarifiedOpenQuestions(content)
	if len(open) == 0 {
		return nil, "", nil, nil, nil, false
	}
	prompt := models.ClarifiedOpenQuestionsRetryFor(req.Language, open)
	chatCtx, cancel := c.turnCtx(ctx, req)
	res, err := c.streamChat(chatCtx, sess.acp, req, prompt, nil)
	cancel()
	if err != nil {
		log.Warn().Err(err).Str("node", req.NodeID).Msg("react open-questions gate re-prompt failed")
		return nil, "", nil, nil, nil, false
	}
	var usage *models.TokenUsage
	var usageByModel models.TokenUsageByModel
	var events []models.AcpEvent
	absorbChat(&usage, &usageByModel, &events, res)
	pending := takeClarifyPending(c.host, req.RunID, req.NodeID)
	if !pending.any() {

		log.Warn().Str("run", req.RunID).Str("node", req.NodeID).
			Int("open_questions", len(open)).
			Msg("react open-questions gate: agent declined to ask; finishing with unresolved notes")
		return nil, "", events, usage, usageByModel, false
	}
	return pending.Questions, res.Narration, events, usage, usageByModel, true
}

// enforcePreflightGate keeps a preflight node open until preflight.json exists
// and is confirmed with empty unresolved. Missing / incomplete product →
// re-prompt (agent may ask_form / ask_question / set_preflight). ok=true when
// new human interaction was raised or the gate still blocks finish.
func (c *acpProvider) enforcePreflightGate(ctx context.Context, req NodeReq, sess *reactSession) (clarifyPending, string, []models.AcpEvent, *models.TokenUsage, models.TokenUsageByModel, bool) {
	content, err := c.host.ReadArtifact(req.RunID, req.Token, mcp.PreflightArtifactName)
	reason := ""
	if err != nil {
		reason = prompts.Text(req.Language, prompts.RuntimePreflightMissing, nil)
	} else if inc := mcp.PreflightIncomplete(content); inc != nil {
		reason = prompts.Message(req.Language, inc)
	} else {
		return clarifyPending{}, "", nil, nil, nil, false
	}
	prompt := models.PreflightRetryFor(req.Language, reason)
	chatCtx, cancel := c.turnCtx(ctx, req)
	res, err := c.streamChat(chatCtx, sess.acp, req, prompt, nil)
	cancel()
	if err != nil {
		log.Warn().Err(err).Str("node", req.NodeID).Msg("preflight gate re-prompt failed")
		return clarifyPending{}, "", nil, nil, nil, false
	}
	var usage *models.TokenUsage
	var usageByModel models.TokenUsageByModel
	var events []models.AcpEvent
	absorbChat(&usage, &usageByModel, &events, res)
	pending := takeClarifyPending(c.host, req.RunID, req.NodeID)
	if pending.any() {
		return pending, res.Narration, events, usage, usageByModel, true
	}
	// Re-check: agent may have set_preflight without asking again.
	content, err = c.host.ReadArtifact(req.RunID, req.Token, mcp.PreflightArtifactName)
	if err == nil && mcp.PreflightIncomplete(content) == nil {
		return clarifyPending{}, "", events, usage, usageByModel, false
	}
	log.Warn().Str("run", req.RunID).Str("node", req.NodeID).Str("reason", reason).
		Msg("preflight gate: still incomplete after re-prompt; keeping dialogue open")
	// Keep open with empty pending — engine sees Done=false via force path only;
	// return ok=true with narration so ReactReply does not finish.
	return clarifyPending{}, res.Narration, events, usage, usageByModel, true
}

// finishReact runs the shared completion path for a react node: ensure the
// declared produces artifact exists (re-prompting the agent to write it),
// snapshot the event log, capture any code changes and return a Done
// ReactTurn with the session still parked. A failed ensure* tears the session
// down. If the agent raises ask_question during ensure*, the session stays
// open and Questions are returned (Done=false) so the engine can auto_clarify
// or wait for a human — never OutcomeRetry-mis-fail.
func (c *acpProvider) finishReact(ctx context.Context, req NodeReq, key string, sess *reactSession, narration string, history []models.ReactMessage, events []models.AcpEvent, usage *models.TokenUsage, usageByModel models.TokenUsageByModel) ReactTurn {

	if pending, err := c.ensureRequiredProducts(ctx, req, sess.acp, &events, &usage, &usageByModel); pending.any() {
		msg := narration
		return ReactTurn{Msg: msg, Questions: pending.Questions, Forms: pending.Forms, Done: false, Events: events, Usage: usage, UsageByModel: usageByModel}
	} else if err != nil {
		events = c.snapshotEvents(ctx, req.Language, sess.sb, events)
		c.closeSession(key)
		return ReactTurn{Done: true, Err: err, Msg: err.Error(), Events: events, Usage: usage,
			Result: NodeResult{Events: events, Usage: usage, UsageByModel: usageByModel}}
	}
	if req.Caps.WritesSchema(models.SchemaPreflight) {
		if gp, msg, ge, gu, gum, ok := c.enforcePreflightGate(ctx, req, sess); ok {
			events = append(events, ge...)
			usage = models.AddTokenUsage(usage, gu)
			usageByModel = models.AddTokenUsageByModel(usageByModel, gum)
			if strings.TrimSpace(msg) == "" {
				msg = narration
			}
			return ReactTurn{Msg: msg, Questions: gp.Questions, Forms: gp.Forms, Done: false, Events: events, Usage: usage, UsageByModel: usageByModel}
		} else if gu != nil || gum != nil {
			events = append(events, ge...)
			usage = models.AddTokenUsage(usage, gu)
			usageByModel = models.AddTokenUsageByModel(usageByModel, gum)
		}
	}
	pending, err := c.ensureOutcome(ctx, req, sess.acp, &events, &usage, &usageByModel)
	if pending.any() {
		return ReactTurn{Msg: narration, Questions: pending.Questions, Forms: pending.Forms, Done: false, Events: events, Usage: usage, UsageByModel: usageByModel}
	}
	if err != nil {
		events = c.snapshotEvents(ctx, req.Language, sess.sb, events)
		c.closeSession(key)
		return ReactTurn{Done: true, Err: err, Msg: err.Error(), Events: events, Usage: usage,
			Result: NodeResult{Events: events, Usage: usage, UsageByModel: usageByModel}}
	}
	events = c.snapshotEvents(ctx, req.Language, sess.sb, events)
	out := map[string]any{"clarified_requirement": narration, "content": narration, "transcript": renderTranscript(history)}
	git := c.captureChanges(ctx, sess.sb, req, out)
	// The session stays parked: the engine's end-of-node git and handoff
	// checks still run in it, then retire it.
	return ReactTurn{Msg: narration, Done: true, Events: events, Usage: usage,
		Result: NodeResult{OutputMd: narration, Outputs: out, Events: events, Git: git, Usage: usage, UsageByModel: usageByModel}}
}

func (c *acpProvider) buildReactOpenPrompt(req NodeReq, seeded []string, sb *sandbox.Sandbox) string {
	return c.buildAgentPrompt(req, seeded, sb) + prompts.Text(req.Language, prompts.ContractClarifyOpenSuffix, nil)
}

// buildReactRehydratePrompt re-opens a dialogue after a crash/restart: the base
// open prompt plus the persisted Q&A transcript as recovery context, instructing
// the agent to resume without re-asking and to await the next human reply.
func (c *acpProvider) buildReactRehydratePrompt(req NodeReq, seeded []string, history []models.ReactMessage, sb *sandbox.Sandbox) string {
	var b strings.Builder
	b.WriteString(c.buildReactOpenPrompt(req, seeded, sb))
	b.WriteString(prompts.Text(req.Language, prompts.RuntimeRehydrate, nil))
	b.WriteString(renderHandoff(req.Language, history))
	return b.String()
}

var errClarifyRebuildFailed = prompts.NewError(prompts.RuntimeClarifyRebuildFailed, nil)

// reopenPoisonedReact drops a Cursor chat id that can no longer be resumed and
// primes a fresh CLI session in the same sandbox. The container and workspace
// stay. A dead connection falls back to rehydrateReact, which already primes.
func (c *acpProvider) reopenPoisonedReact(ctx context.Context, req NodeReq, sess **reactSession, history []models.ReactMessage) error {
	cur := *sess
	if cur == nil || cur.acp == nil {
		return errClarifyRebuildFailed
	}
	err := cur.acp.RestartAgent(ctx)
	if err != nil {
		if cur.acp.IsConnected() {
			return err
		}
		key := reactKey(req)
		c.mu.Lock()
		delete(c.sessions, key)
		c.mu.Unlock()
		c.discardSandbox(ctx, req, cur.sb, cur.acp, cur.home, nil)
		next := c.rehydrateReact(ctx, req, historyWithoutTrailingHuman(history))
		if next == nil {
			return errClarifyRebuildFailed
		}
		*sess = next
		return nil
	}
	prime := c.buildReactRehydratePrompt(req, c.upstreamArtifacts(req), historyWithoutTrailingHuman(history), cur.sb)
	_, err = c.handOff(ctx, cur.acp, req, prime, nil)
	return err
}

// handOffLostContext gives an agent that a model or tool switch restarted
// without its native conversation the dialogue before the current message,
// which ends dialogue.Messages. A pending /compact or /new rebuilds the
// context itself. It reports whether a handoff was sent; on failure the
// session stays marked and the next turn tries again.
func (c *acpProvider) handOffLostContext(ctx context.Context, req NodeReq, sess *reactSession, dialogue models.ChatContext) (bool, error) {
	if !sess.contextLost {
		return false, nil
	}
	prior := historyWithoutTrailingHuman(dialogue.Messages)
	if dialogue.Pending != "" || len(prior) == 0 {
		sess.contextLost = false
		return false, nil
	}
	if _, err := c.handOff(ctx, sess.acp, req, c.buildReactRehydratePrompt(req, c.upstreamArtifacts(req), prior, sess.sb), nil); err != nil {
		return false, err
	}
	sess.contextLost = false
	return true, nil
}

func historyWithoutTrailingHuman(history []models.ReactMessage) []models.ReactMessage {
	if len(history) > 0 && history[len(history)-1].Role == models.ReactMessageRoleHuman {
		return history[:len(history)-1]
	}
	return history
}

func reactKey(req NodeReq) string { return req.RunID + "|" + req.NodeID }

// rebuildReactSession discards a lost parked session and rehydrates the
// dialogue (without its trailing human message) in a fresh sandbox.
func (c *acpProvider) rebuildReactSession(ctx context.Context, req NodeReq, lost *reactSession, history []models.ReactMessage) *reactSession {
	if sess, found, err := c.restoreReactEnvironment(ctx, req, historyWithoutTrailingHuman(history)); found {
		if err != nil {
			log.Warn().Err(err).Str("run", req.RunID).Msg("workflow environment recovery deferred")
		}
		return sess
	}
	if lost != nil {
		key := reactKey(req)
		c.mu.Lock()
		delete(c.sessions, key)
		c.mu.Unlock()
		c.discardSandbox(ctx, req, lost.sb, lost.acp, lost.home, nil)
	}
	prior := history
	if len(prior) > 0 && prior[len(prior)-1].Role == models.ReactMessageRoleHuman {
		prior = prior[:len(prior)-1]
	}
	return c.rehydrateReact(ctx, req, prior)
}

// parkReactSession stores a live sandbox+ACP session for later ReactReply.
func (c *acpProvider) parkReactSession(req NodeReq, sb *sandbox.Sandbox, acp *sandbox.ACPClient, home string) *reactSession {
	key := reactKey(req)
	sess := &reactSession{sb: sb, acp: acp, home: home}
	// A rebuilt sandbox may already be launched on the chosen group; record
	// it so the next alignment does not restart the tool for nothing.
	if acp != nil {
		if exec := acp.Execution(); exec != nil {
			if id := strings.TrimSpace(exec.ConfigurationID); id != "" && id != c.defaultConfigurationID(req) {
				sess.routeConfigurationID = id
			}
		}
	}
	c.mu.Lock()
	c.sessions[key] = sess
	c.live[key] = liveNodeSandbox{sb: sb, language: req.Language}
	host, port := "", 0
	if sb != nil {
		host, port = sb.Host, sb.Port
	}
	c.mu.Unlock()
	c.noteBridgeLive(req.RunID, req.NodeID, "")
	if c.timeline != nil && sb != nil {
		c.timeline.startIngest(req.RunID, req.NodeID, host, port, sb.Password, req.Language, acpTurnBusy(acp, c.emit != nil))
	}
	if registry, ok := c.registry.(RunSandboxRecovery); ok && sb != nil {
		registry.ParkRunSandbox(sb.Name)
	}
	return sess
}

// clarifyInjectOpenPrompt is true until a clarify dialogue has completed a
// real opening LLM turn. Failed / interrupted agent bubbles do not count —
// retry must still receive the open contract (ReactOpen never chatted).
func clarifyInjectOpenPrompt(req NodeReq, history []models.ReactMessage) bool {
	if !req.Caps.Clarify() {
		return false
	}
	prior := history
	if len(prior) > 0 && prior[len(prior)-1].Role == models.ReactMessageRoleHuman {
		prior = prior[:len(prior)-1]
	}
	return !clarifyHasOpenedTurn(prior)
}

// clarifyHasOpenedTurn reports a successful clarify agent turn (not a
// platform failure / interrupt placeholder). Used to decide open-prompt
// injection and whether rehydrate may skip priming.
func clarifyHasOpenedTurn(history []models.ReactMessage) bool {
	for _, m := range history {
		if m.Role != models.ReactMessageRoleAgent {
			continue
		}
		if m.Interrupted || isClarifyFailedOpenMessage(m) {
			continue
		}
		if strings.TrimSpace(m.Text) != "" || len(m.Questions) > 0 || len(m.Images) > 0 {
			return true
		}
	}
	return false
}

// chatFailureMaxLen caps provider error bodies so a long stderr dump cannot
// blow up the persisted React conversation JSON.
const chatFailureMaxLen = 2000

// chatFailure returns the provider-side failure text when the bridge reported
// prompt_done but the turn actually failed (stopReason=failed/refusal and/or an
// error_text body). Empty means the turn completed normally.
func chatFailure(res *sandbox.ChatResult) string {
	if res == nil {
		return ""
	}
	text := strings.TrimSpace(res.ErrorText)
	if !res.Failed && text == "" {
		return ""
	}
	if text == "" {
		reason := strings.TrimSpace(string(res.StopReason))
		if reason == "" {
			reason = "failed"
		}
		text = "stopReason=" + reason
	}
	return truncateChatFailure(text)
}

func truncateChatFailure(s string) string {
	if len(s) <= chatFailureMaxLen {
		return s
	}
	return s[:chatFailureMaxLen] + "…"
}

// withFailureBanner appends banner after any narration so a partial reply
// is preserved rather than replaced.
func withFailureBanner(narration, banner string) string {
	n := strings.TrimSpace(narration)
	if n == "" {
		return banner
	}
	return n + "\n" + banner
}

func isClarifyFailedOpenMessage(m models.ReactMessage) bool {
	if m.Role != models.ReactMessageRoleAgent {
		return false
	}
	switch m.FailureKind {
	case models.ReplyFailureClarifyOpen, models.ReplyFailureClarifyReply, models.ReplyFailureClarifySessionLost, models.ReplyFailureInterrupted:
		return true
	case models.ReplyFailureUnset:
		if m.Outcome == models.OutcomeOK || m.Outcome == models.OutcomeEmpty {
			return false
		}
		// Older transcripts lack FailureKind.
	default:
		return false
	}
	s := strings.TrimSpace(m.Text)
	switch {
	case s == "(已中断)":
		return true
	case strings.HasPrefix(s, "(澄清回复失败:"):
		return true
	case strings.HasPrefix(s, "(澄清会话已失效"):
		return true
	default:
		return false
	}
}

func mergePromptImages(a, b []models.PromptImage) []models.PromptImage {
	if len(a) == 0 {
		return b
	}
	if len(b) == 0 {
		return a
	}
	// Preallocate from one side only — avoid len(a)+len(b) (CodeQL go/allocation-size-overflow).
	out := make([]models.PromptImage, 0, len(a))
	out = append(out, a...)
	out = append(out, b...)
	return out
}

// chatResultToEvents flattens a ChatResult into ordered AcpEvents for the run
// timeline. Thin wrapper over the shared sandbox converter (single source of
// truth for the event shape). Do not add a second truncate path here — thought
// fullness is owned by ChatResult.AcpEvents (plan g1.2).
func chatResultToEvents(res *sandbox.ChatResult) []models.AcpEvent {
	return res.AcpEvents()
}

// handoffNarrations is the text already sealed by a same-turn continuation.
// It comes from this turn's ChatResult, not the session event log, so an older
// turn cannot be copied into the new row.
func handoffNarrations(res *sandbox.ChatResult) []string {
	if res == nil {
		return nil
	}
	var out []string
	for _, seg := range res.Segments {
		text := strings.TrimSpace(seg.Narration)
		if text == "" {
			continue
		}
		out = append(out, text)
	}
	return out
}
