package engine

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/cocofhu/grasp/internal/apperr"
	"github.com/cocofhu/grasp/internal/audit"
	auditapi "github.com/cocofhu/grasp/internal/audit/api"
	"github.com/cocofhu/grasp/internal/blob"
	"github.com/cocofhu/grasp/internal/models"
	gatenode "github.com/cocofhu/grasp/internal/models/nodereg"
	"github.com/cocofhu/grasp/internal/prompts"
	"github.com/cocofhu/grasp/internal/runtime"

	"github.com/rs/zerolog/log"
	"gorm.io/gorm"
)

var (
	errGateNodeNotFound    = apperr.New(http.StatusBadRequest, apperr.NodeNotFound, "gate node not found", nil)
	errServerHalting       = apperr.New(http.StatusServiceUnavailable, apperr.ServerHalting, "server is shutting down", nil)
	errRunAlreadyEnded     = apperr.New(http.StatusBadRequest, apperr.RunEnded, "run already ended", nil)
	errGateAlreadyResolved = apperr.New(http.StatusBadRequest, apperr.GateAlreadyResolved, "gate already resolved", nil)
	errReactNodeNotFound   = apperr.New(http.StatusBadRequest, apperr.NodeNotFound, "react node not found", nil)
	errEmptyReply          = apperr.New(http.StatusBadRequest, apperr.ReplyContentRequired, "text, images, or annotations required", nil)

	ErrReviewBusy  = apperr.New(http.StatusConflict, apperr.ReviewPending, "a review is running or has queued messages; cancel it or wait before confirming", nil)
	ErrClarifyBusy = apperr.New(http.StatusConflict, apperr.ClarifyPending, "a clarification is running or has queued messages; cancel it or wait before ending it", nil)
)

// validateGateForm enforces a human_gate's form contract on resume. A field is
// mandatory when it is itself marked required, or when the chosen action sets
// RequireForm (e.g. a reject action that must carry a review comment). Returns
// an error naming the first missing field so the gate stays pending.
func validateGateForm(gate models.Gate, action string, form map[string]any) error {
	requireAll := false
	for _, a := range gate.Actions {
		if a.ID == action && a.RequireForm {
			requireAll = true
			break
		}
	}
	for _, f := range gate.Form {
		if !f.Required && !requireAll {
			continue
		}
		if isBlank(form[f.Key]) {
			label := f.Label
			if label == "" {
				label = f.Key
			}
			return apperr.New(http.StatusBadRequest, apperr.GateFormRequired, "fill in "+label+" before submitting", map[string]any{"field": label})
		}
	}
	return nil
}

// isConfiguredGateAction reports whether action is one of the gate's buttons.
// Trimmed like gateshare.IsWhitelistedExternalAction so a share link that
// passed its whitelist is never consumed and then rejected here.
func isConfiguredGateAction(gate models.Gate, action string) bool {
	action = strings.TrimSpace(action)
	if action == "" {
		return false
	}
	for _, a := range gate.Actions {
		if a.ID == action {
			return true
		}
	}
	return false
}

// ResumeGate resolves a paused human_gate and continues the FSM.
func (e *Engine) ResumeGate(runID, nodeID, action string, form map[string]any) error {
	return e.ResumeGateAs(runID, nodeID, action, form, "")
}

type resumeGateOpts struct {
	skipFormValidate bool
	callerKind       models.CallerKind
	externalName     string
}

// ResumeGateAs is like ResumeGate but records the reviewer username on outputs
// and audit. Empty reviewer → system + unattributable (no fabricated names).
func (e *Engine) ResumeGateAs(runID, nodeID, action string, form map[string]any, reviewer string) error {
	if e.IsHalted() {
		return errServerHalting
	}
	unlock := e.lockResume(runID + ":" + nodeID)
	defer unlock()
	return e.resumeGateLocked(runID, nodeID, action, form, reviewer, resumeGateOpts{})
}

// latestPendingGate finds the current visit when a run loops back to a gate.
// Resolved gates from earlier visits remain in the history.
func (e *Engine) latestPendingGate(runID, nodeID string) (models.Gate, error) {
	var gate models.Gate
	if err := e.db.Where("run_id = ? AND node_id = ?", runID, nodeID).Order("iteration desc, id desc").First(&gate).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return gate, apperr.New(http.StatusBadRequest, apperr.GateNotPending, "no pending gate", nil)
		}
		return gate, apperr.Wrap(err, http.StatusInternalServerError, apperr.RequestFailed, "could not read the pending gate", nil)
	}
	if gate.Resolved {
		return gate, errGateAlreadyResolved
	}
	return gate, nil
}

func (e *Engine) resumeGateLocked(runID, nodeID, action string, form map[string]any, reviewer string, opts resumeGateOpts) error {
	c, err := e.loadCtx(runID)
	if err != nil {
		return err
	}
	node := c.graph.FindNode(nodeID)
	if node == nil || node.Type != models.NodeTypeHumanGate {
		return errGateNodeNotFound
	}
	// A gate on a terminated run is no longer actionable (the run was cancelled
	// or already finished while paused); reject rather than reviving it.
	switch c.run.Status {
	case models.RunStatusCancelled, models.RunStatusFailed, models.RunStatusCompleted:
		return errRunAlreadyEnded
	case models.RunStatusUnknown, models.RunStatusQueued, models.RunStatusRunning, models.RunStatusWaitingHuman:
	}
	gate, err := e.latestPendingGate(runID, nodeID)
	if err != nil {
		return err
	}
	if !isConfiguredGateAction(gate, action) {
		return apperr.New(http.StatusBadRequest, apperr.GateActionInvalid, fmt.Sprintf("invalid gate action %q", action), nil)
	}
	// Validate the form before locking the gate as resolved: a field marked
	// required, or any field when the chosen action requires the form (e.g. a
	// "reject" action that mandates a comment), must be non-blank.
	if !opts.skipFormValidate && !shouldSnapshotPreviewIssues(node) {
		if err := validateGateForm(gate, action, form); err != nil {
			return err
		}
	}
	gate.Resolved = true
	logDB(e.db.Save(&gate), runID, "resolve gate")

	// Expose action, assign it to the configured global var,
	// and leave through the edge whose sourceHandle is the action id.
	outVar := firstNonEmptyStr(str(node.Config["output_var"]), "action")
	c.setVar(outVar, action)
	e.persistVar(runID, outVar, action)
	// Persist each form field as a global variable too, so downstream nodes
	// and conditional injection can reference the reviewer's input (e.g. the
	// review comment) via {{vars.<key>}}.
	for k, v := range form {
		if k == "" {
			continue
		}
		c.setVar(k, v)
		e.persistVar(runID, k, v)
	}
	// human_gate only when body is page.html (HtmlPreview Issue path).
	// Avoid wiping vars.preview_issues on comment-only gates.
	if shouldSnapshotPreviewIssues(node) {
		var lifeErr error
		if isPassGateAction(action) {
			// Pass must force-clear snapshot vars (bypass empty-list skip) and
			// resolve any residual open issues for this node.
			e.forceClearPreviewIssueVars(c, runID)
			lifeErr = e.markPreviewIssuesResolvedByNode(runID, nodeID)
		} else {
			lifeErr = e.snapshotPreviewIssues(c, runID, nodeID)
		}
		if lifeErr != nil {
			// Gate was already marked resolved above; roll it back so the
			// reviewer can retry instead of leaving "vars snapshotted / DB
			// still open" half-success that falsely re-locks Pass.
			gate.Resolved = false
			logDB(e.db.Save(&gate), runID, "rollback gate after preview-issue lifecycle failure")
			return lifeErr
		}
	}
	reviewerActor := audit.ActorFromUsername(reviewer)
	outputs := map[string]any{"action": action, "form": form, "reviewer_id": reviewerActor.Username, outVar: action}
	if reviewerActor.Unattributable {
		outputs["reviewer_unattributable"] = true
	}
	outcome := nodeOutcome{status: models.NodeRunStatusCompleted, outputs: outputs, outputMd: prompts.Text(c.graph.LanguageOf(node), prompts.NodeGateDecision, prompts.Args{"Action": action}), handle: action}
	e.saveState(c, node, outcome)
	c.nodeOutputs[nodeID] = outcome.outputs
	// Retire the upstream producer's parked review session (kept alive so this
	// gate could ReAct-reject into it): the decision is final now, so its
	// sandbox is released. No-op when there was no parked session.
	e.retireGateUpstreamSession(c, node)
	e.appendTrace(c, models.TraceEntry{NodeID: nodeID, Event: models.TraceEventResume, Detail: "action=" + action})
	e.appendTrace(c, models.TraceEntry{NodeID: nodeID, Event: models.TraceEventExit})
	log.Info().Str("run_id", runID).Str("node_id", nodeID).Str("transition", "resume").Msg("gate resumed")

	// Audit: gate decision with real Session actor when provided.
	rec := auditapi.Record{
		Actor:        audit.ActorFromUsername(reviewer),
		Action:       models.AuditActionGateDecide,
		ResourceType: "gate",
		ResourceID:   nodeID,
		RunID:        runID,
		NodeID:       nodeID,
		Outcome:      string(models.AuditOutcomeOK),
		Summary:      "gate " + action,
		Payload: map[string]any{
			"runId":  runID,
			"action": action,
			"nodeId": nodeID,
			"form":   form,
		},
	}
	if opts.callerKind != models.CallerKindUnset {
		rec.CallerKind = string(opts.callerKind)
		if opts.externalName != "" {
			rec.Payload["externalName"] = opts.externalName
		}
		rec.Payload["external"] = true
		if opts.callerKind == models.CallerKindExternal {
			rec.Summary = "external gate " + action
		}
	}
	e.recordAudit(rec)

	if e.shareRevoker != nil && node.Type == models.NodeTypeHumanGate {
		e.shareRevoker.RevokeUnusedForGate(e.db.Statement.Context, runID, nodeID, gate.Iteration)
	}

	next := e.routeSuccess(c, node, outcome)
	if next == "" {
		e.finish(runID, models.RunStatusCompleted)
		return nil
	}
	e.rememberHandoffTarget(c, next)
	go e.resumeAdmitted(runID, next)
	return nil
}

// shouldSnapshotPreviewIssues reports whether resume should write
// vars.preview_issues for this gate. human_gate only when body_template binds
// page.html (HtmlPreview Issue path). Agents with a preview clear
// preview_issues on review confirm instead.
func shouldSnapshotPreviewIssues(node *models.Node) bool {
	if node == nil {
		return false
	}
	if node.Type != models.NodeTypeHumanGate {
		return false
	}
	for _, p := range gatenode.GatePrimaryProducts(node, nil) {
		if p.Name == "page.html" || p.OutputKey == string(models.WorkflowOutputKeyPage) {
			return true
		}
	}
	return false
}

// previewIssuesVarNonEmpty reports whether an existing preview_issues value
// carries text and/or images (used to avoid empty snapshots wiping prior data).
func previewIssuesVarNonEmpty(v any) bool {
	if v == nil {
		return false
	}
	if ct := models.AsCompositeText(v); ct != nil {
		return strings.TrimSpace(ct.Text) != "" || len(ct.Images) > 0
	}
	switch t := v.(type) {
	case string:
		return strings.TrimSpace(t) != ""
	default:
		return false
	}
}

// isPassGateAction reports whether the gate action is a Pass/approve path
// (same ids as GateApproval PASS_ACTION_IDS).
func isPassGateAction(action string) bool {
	return action == string(models.GateActionKeywordPass) || action == string(models.GateActionKeywordApprove)
}

// forceClearPreviewIssueVars clears the PreviewIssue snapshot variables so Pass
// never leaves stale Fail text for downstream consumers.
func (e *Engine) forceClearPreviewIssueVars(c *execCtx, runID string) {
	c.setVar("preview_issues", "")
	e.persistVar(runID, "preview_issues", "")
	c.setVar("preview_issues_count", 0)
	e.persistVar(runID, "preview_issues_count", 0)
}

// markPreviewIssuesResolvedByNode bulk-marks open PreviewIssues for this
// run+node as resolved (engine-owned lifecycle; downstream must not call this).
// Returns the DB error so ResumeGate can abort and roll back rather than
// advancing with open rows still locking Pass on rereview.
func (e *Engine) markPreviewIssuesResolvedByNode(runID, nodeID string) error {
	if err := e.issues.MarkResolvedByNode(runID, nodeID); err != nil {
		log.Error().Str("run_id", runID).Str("node_id", nodeID).Err(err).
			Msg("mark preview issues resolved: update failed")
		return fmt.Errorf("mark preview issues resolved: %w", err)
	}
	return nil
}

// snapshotPreviewIssues writes the human-reported preview issues for this
// human_gate (HtmlPreview) node into two run variables:
//   - preview_issues: a composite {text, images[]} value whose text is a
//     numbered list of the problems and whose images are every attached
//     screenshot, so a downstream node referencing {{vars.preview_issues}}
//     gets the problems injected AND the screenshots attached to its prompt.
//   - preview_issues_count: the number of issues, for optional guard routing.
//
// It is a snapshot at resume time (the point the reviewer submits 退回),
// which is when the full set of reported issues is known. Only status=open
// rows are included; after a successful write, those rows are MarkResolved
// so a later review does not lock Pass on already-handled issues.
// When this node has no open issues but the run already holds a non-empty
// preview_issues (e.g. an earlier gate), leave the prior snapshot intact.
// Load failure aborts without MarkResolved so open rows stay actionable.
// MarkResolved failure is returned so ResumeGate can roll back the gate.
func (e *Engine) snapshotPreviewIssues(c *execCtx, runID, nodeID string) error {
	issues, err := e.issues.OpenByRunNode(runID, nodeID)
	if err != nil {
		// Do not write vars or MarkResolved: downstream must not lose context
		// while open issues are cleared from the gate UI. Resume continues —
		// open rows stay actionable for the next review (NFR).
		log.Error().Str("run_id", runID).Str("node_id", nodeID).Err(err).
			Msg("snapshot preview issues: load failed")
		return nil
	}

	if len(issues) == 0 && previewIssuesVarNonEmpty(c.vars["preview_issues"]) {
		log.Info().Str("run_id", runID).Str("node_id", nodeID).
			Msg("snapshot preview issues: skip empty overwrite of existing vars")
		return nil
	}

	var b strings.Builder
	var images []models.PromptImage
	for i, is := range issues {
		fmt.Fprintf(&b, "%d. ", i+1)
		if s := strings.TrimSpace(is.Selector); s != "" {
			b.WriteString(c.runText(prompts.EnginePreviewIssueSelected, prompts.Args{"Selector": s}))
		}
		b.WriteString(strings.TrimSpace(is.Body))
		if n := len(is.Images); n > 0 {
			b.WriteString(c.runText(prompts.EnginePreviewIssueImages, prompts.Args{"N": n}))
			for _, image := range is.Images {
				images = append(images, models.PromptImage(image))
			}
		}
		b.WriteString("\n")
	}

	value := any(strings.TrimSpace(b.String()))
	if len(images) > 0 {
		value = models.CompositeText{Text: strings.TrimSpace(b.String()), Images: images}
	}
	c.setVar("preview_issues", value)
	e.persistVar(runID, "preview_issues", value)
	c.setVar("preview_issues_count", len(issues))
	e.persistVar(runID, "preview_issues_count", len(issues))

	// Snapshot succeeded — close the lifecycle for this node's open issues.
	return e.markPreviewIssuesResolvedByNode(runID, nodeID)
}

// ReactReply advances a react clarify dialogue OR a post-run ReAct review
// dialogue. For a clarify (react) node completion is agent-driven (finishes
// when the agent raises no further questions, force, or the round cap). For a
// review node the two actions are explicit: force=false does one in-place edit
// and STAYS paused ("继续改"); force=true asks the agent to wrap up leftover
// dirty git (if any), re-validates the store snapshot, and advances the FSM
// ("确认并流转").
// Annotations are folded into the human instruction so the agent edits the
// exact cited spots on revise turns.
//
// Non-force clarify and review turns enqueue onto the platform FIFO and return
// immediately; human/agent bubbles materialize on turn_begin.
func (e *Engine) ReactReply(runID, nodeID, humanText string, images []models.PromptImage, annotations []models.ReactAnnotation, force bool) error {
	return e.ReactReplyAs("", runID, nodeID, humanText, images, annotations, force)
}

// ReactReplyAs is ReactReply sent by owner (a pagebridge owner id).
func (e *Engine) ReactReplyAs(owner, runID, nodeID, humanText string, images []models.PromptImage, annotations []models.ReactAnnotation, force bool) error {
	return e.routeReactReply(owner, runID, nodeID, humanText, images, annotations, force, false, false, "")
}

// ReactConfirmAs is ReactReplyAs(force=true). With abortRunning, an agent turn
// the sandbox is still running outside the platform FIFO (ErrSandboxBusy) is
// cancelled first instead of failing the confirm.
func (e *Engine) ReactConfirmAs(owner, runID, nodeID, humanText string, images []models.PromptImage, annotations []models.ReactAnnotation, abortRunning bool, refs ...models.MessageReference) error {
	return e.routeReactReply(owner, runID, nodeID, humanText, images, annotations, true, false, abortRunning, "", refs...)
}

// ReactReplyRetryLastAs covers the last human turn, sent by owner, after an
// empty/failed agent reply without inserting another human row (plan g2.1).
func (e *Engine) ReactReplyRetryLastAs(owner, runID, nodeID string) error {
	return e.routeReactReply(owner, runID, nodeID, "", nil, nil, false, true, false, "")
}

func (e *Engine) reactReply(owner, runID, nodeID, humanText string, images []models.PromptImage, annotations []models.ReactAnnotation, force, retryLast, abortRunning bool, clientMessageID string, refs ...models.MessageReference) error {
	if e.IsHalted() {
		return errServerHalting
	}
	if retryLast && force {
		return apperr.New(http.StatusBadRequest, apperr.RetryForceConflict, "retryLast cannot be combined with force", nil)
	}
	// A clarify reply to an ended visit is refused before attachments are
	// ingested so the 409 echoes them exactly as the client sent them.
	if !force && !retryLast && e.nodeIsClarify(runID, nodeID) {
		dropped := &DroppedTurn{ClientMessageID: clientMessageID, Text: humanText, Images: images, Annotations: annotations}
		if err := e.errIfClarifyVisitEnded(runID, nodeID, false, dropped); err != nil {
			return err
		}
	}
	var err error
	if !retryLast {
		images, err = blob.IngestPromptImages(context.Background(), e.blobs, images)
		if err != nil {
			return fmt.Errorf("ingest attachments: %w", err)
		}
	}

	cPeek, peekErr := e.loadCtx(runID)
	if peekErr == nil {
		if n := cPeek.graph.FindNode(nodeID); n != nil {
			if isReviewNode(n) {
				if retryLast {
					return apperr.New(http.StatusBadRequest, apperr.RetryDialogueUnsupported, "retryLast is only supported for clarify/approve dialogues", nil)
				}
				// Review !force: enqueue onto the platform FIFO and return
				// immediately — human/agent bubbles materialize on turn_begin.
				if !force {
					var convPeek models.ReactConversation
					if err := e.db.Where("run_id = ? AND node_id = ?", runID, nodeID).
						Order("iteration desc, id desc").First(&convPeek).Error; err != nil {
						return errNoReviewConversation
					}
					if convPeek.Done {
						return ErrReactAlreadyDone
					}
					_, err := e.enqueueReactTurn(runID, nodeID, humanText, images, annotations, "node", "", models.ConversationKindReview, false, owner, false, clientMessageID, refs...)
					return err
				}
				// Review force (确认并流转): only when ready (no active turn, empty queue).
				// Cancel ≠ confirm — do not preempt via RetireSession while busy.
				if !e.ReviewSessionReady(runID, nodeID) {
					return ErrReviewBusy
				}
				if err := e.checkLiveClosed(runID, nodeID); err != nil {
					return err
				}
				if err := e.ensureSandboxIdleForConfirm(runID, nodeID, abortRunning); err != nil {
					return err
				}
			} else if n.Caps.Clarify() && !force {
				// Classic clarify !force: same FIFO / WS / refresh-resume as review.
				var convPeek models.ReactConversation
				if err := e.db.Where("run_id = ? AND node_id = ?", runID, nodeID).
					Order("iteration desc, id desc").First(&convPeek).Error; err != nil {
					return errNoReviewConversation
				}
				if convPeek.Done {
					return ErrReactAlreadyDone
				}
				if retryLast {
					_, err := e.enqueueClarifyRetryLast(owner, runID, nodeID)
					return err
				}
				_, err := e.EnqueueClarifyTurnWithIDAs(owner, runID, nodeID, clientMessageID, humanText, images, annotations, refs...)
				return err
			} else if n.Caps.Clarify() && force {
				// Clarify force finish: only when session idle (no in-flight / queue).
				if !e.ReviewSessionReady(runID, nodeID) {
					return ErrClarifyBusy
				}
				if err := e.checkLiveClosed(runID, nodeID); err != nil {
					return err
				}
				if err := e.ensureSandboxIdleForConfirm(runID, nodeID, abortRunning); err != nil {
					return err
				}
			}
		}
	}

	// Hold the per-conversation lock across the whole reply (including the slow
	// provider call) so a duplicate submit — e.g. after a page refresh re-enables
	// the button while this request is still in flight — waits here. A confirm
	// that already advanced the node leaves conv.Done set and is rejected with
	// "react already done". A confirm that only marked Done while the visit is
	// still waiting_human (the send failed, or the process restarted after that
	// early write) is reopened below so the same click can run again.
	unlock := e.lockResume(runID + ":" + nodeID)
	defer unlock()

	c, err := e.loadCtx(runID)
	if err != nil {
		return err
	}
	node := c.graph.FindNode(nodeID)
	if node == nil || (!node.Caps.Clarify() && !isReviewNode(node)) {
		return errReactNodeNotFound
	}
	if err := e.checkAgentProfile(c, node); err != nil {
		return err
	}
	// Reply to the LATEST conversation for this node (highest iteration): a
	// loop-back opens a fresh dialogue per visit; older done ones are history.
	var conv models.ReactConversation
	if err := e.db.Where("run_id = ? AND node_id = ?", runID, nodeID).Order("iteration desc, id desc").First(&conv).Error; err != nil {
		return errNoReviewConversation
	}
	if conv.Done {
		// The early Done write is how a confirm leaves the inbox before the
		// model call returns. If that call never finished the visit, the next
		// 确认并流转 must be able to run again. Clarify and review share this
		// gate; reviewReply still owns the review wrap-up below.
		if force && e.confirmStillWaiting(runID, nodeID, c.run.Status) {
			conv.Done = false
			logDB(e.db.Save(&conv), runID, "reopen react for retry confirm")
			// The previous confirm did not finish this visit. Do not keep
			// reporting the successor it guessed.
			e.clearPendingAuto(c)
		} else {
			return ErrReactAlreadyDone
		}
	}

	// Review force: human turn is recorded, then git wrap-up + finalize.
	// Review !force already returned via EnqueueReviewTurnAs above.
	if isReviewNode(node) {
		if !force {
			return errors.New("internal: review non-force must enqueue")
		}
		now := time.Now().Format(time.RFC3339)
		refs, prompt := e.pinSyncReferences(node.EffectiveLanguage(), runID, nodeID, refs, renderReviewHuman(node.EffectiveLanguage(), humanText, annotations))
		conv.Messages = append(conv.Messages, models.ReactMessage{Role: models.ReactMessageRoleHuman, Text: humanText, At: now,
			Images: images, Annotations: annotations, References: refs})
		logDB(e.db.Save(&conv), runID, "save react human turn")
		return e.reviewReply(c, node, &conv, prompt, images, true)
	}

	// Classic clarify !force already returned via EnqueueClarifyTurnAs above.
	// Only force wrap-up remains on the synchronous path.
	if !force {
		return errors.New("internal: clarify non-force must enqueue")
	}

	now := time.Now().Format(time.RFC3339)
	refs, effective := e.pinSyncReferences(node.EffectiveLanguage(), runID, nodeID, refs, renderReviewHuman(node.EffectiveLanguage(), humanText, annotations))
	humanMsg := models.ReactMessage{Role: models.ReactMessageRoleHuman, Text: humanText, At: now,
		Images: images, Annotations: annotations, References: refs}
	conv.Messages = append(conv.Messages, humanMsg)
	logDB(e.db.Save(&conv), runID, "save react human turn")

	// Leave the pending inbox immediately (mirrors ResumeGate resolving before
	// slow work): refresh/reopen must not resurface this item while wrap-up runs.
	// Roll back Done when the agent stays open (questions / unfinished).
	conv.Done = true
	logDB(e.db.Save(&conv), runID, "confirm leave pending (force)")
	// The wrap-up reply has not returned, so the successor has no running
	// visit yet. Record it now when the positive outlet is already one
	// automatic agent; the list reads this before rememberHandoffTarget.
	e.notePendingAuto(c, node)

	req := e.nodeReq(c, node)
	t := e.provider.ReactReply(context.Background(), req, conv.Messages, effective, images, force)
	replyEvents := t.Events
	agentMsg := models.ReactMessage{Role: models.ReactMessageRoleAgent, Text: t.Msg,
		At: time.Now().Format(time.RFC3339), Questions: t.Questions, Forms: t.Forms,
		Interrupted: t.Interrupted, OpID: t.OpID, Tools: models.ToolsFromEvents(replyEvents), Parts: models.PartsForReply(replyEvents, t.Msg)}
	applyReplyMetadata(&agentMsg, t)
	conv.Messages = append(conv.Messages, agentMsg)

	// A model/send error (including finishReact's agent-chat failure, which
	// comes back Done with Err set) stays in the dialogue. Product-contract
	// misses have Err == nil and still fail the node below.
	if !t.Done || t.Err != nil {
		conv.Done = false
		why := "reopen react after force stay-open"
		if t.Err != nil {
			why = "reopen react after force chat error"
		}
		logDB(e.db.Save(&conv), runID, why)
		e.clearPendingAuto(c)
		// Early Done made pauseStillPending false, so the opening driver's
		// finish("waiting_human") may have been skipped and the run left
		// "running". Restore the pause now that the dialogue is open again.
		e.finish(runID, models.RunStatusWaitingHuman)
		// Persist this turn's MCP tool calls now (the node stays paused without a
		// saveState) so the timeline reflects every react round, not just the
		// opening one.
		e.flushMcpCalls(runID, nodeID)
		e.flushTokenUsage(runID, nodeID, t.Usage, t.UsageByModel)
		e.publishReact(runID, nodeID)
		if t.Interrupted {
			return errConfirmTurnTimeout
		}
		if t.Err != nil {
			return t.Err
		}
		return apperr.New(http.StatusConflict, apperr.ConfirmIncomplete, "there are open questions or unfinished wrap-up work", nil)
	}

	logDB(e.db.Save(&conv), runID, "finish react conversation")

	r := e.finishNode(c, node, nodeOutcome{status: models.NodeRunStatusCompleted, result: &t.Result},
		finishOpts{trigger: triggerConfirm, retire: true, conv: &conv, resumeDetail: prompts.TraceReactDone})
	if r.reopen != nil {
		return r.reopen
	}
	if r.next != "" {
		go e.resumeAdmitted(runID, r.next)
	}
	return nil
}

// setAdmissionTarget records the node a restart should continue from.
// It does not change run status.
func (e *Engine) setAdmissionTarget(c *execCtx, nodeID string) {
	if c == nil || c.run == nil || nodeID == "" {
		return
	}
	if c.run.Checkpoints == nil {
		c.run.Checkpoints = map[string]map[string]any{}
	}
	c.run.Checkpoints[admissionFromCheckpoint] = map[string]any{"node": nodeID}
}

// rememberHandoffTarget persists the node the live driver is about to enter
// when the transition write did not already store it. Status stays as it is:
// queueing now would let the dispatcher start a second driver beside the
// goroutine that is about to call resumeAdmitted.
func (e *Engine) rememberHandoffTarget(c *execCtx, target string) {
	if c == nil || target == "" {
		return
	}
	if node, ok := e.admissionFromNode(*c.run); ok && node == target {
		return
	}
	e.setAdmissionTarget(c, target)
	logDB(e.db.Model(&models.Run{}).Where("id = ?", c.run.ID).
		Select("Checkpoints").Updates(&models.Run{Checkpoints: c.run.Checkpoints}), c.run.ID, "remember handoff target")
}

// confirmStillWaiting reports that a force confirm has not finished this
// visit. The node's latest execution is still waiting for a person. The run
// itself may still say "running": the early Done write makes pauseStillPending
// false, so finish(waiting_human) never lands and the run stays "running".
// A confirm that already advanced the FSM leaves this node completed, failed,
// or cancelled, and a late duplicate stays "react already done".
func (e *Engine) confirmStillWaiting(runID, nodeID string, runStatus models.RunStatus) bool {
	if !runStatus.IsActive() {
		return false
	}
	var sr models.StateRun
	if err := e.db.Where("run_id = ? AND node_id = ?", runID, nodeID).
		Order("iteration desc, id desc").First(&sr).Error; err != nil {
		return false
	}
	return sr.Status == models.NodeRunStatusWaitingHuman
}

// ResumeFrom re-drives a terminated (failed/cancelled) run from a chosen node,
// reusing the persisted variables, node outputs and artifacts already produced
// by the original run. This is "continue from the failure position": after a
// transient fault (e.g. a sandbox/ACP hiccup) has cleared, the operator retries
// the offending node instead of re-running the whole workflow from scratch.
//
// When nodeID is empty it resumes from the node that failed (the most recent
// failed execution). The re-entry opens a fresh StateRun for that node (the old
// failed row stays as history) and the FSM continues from there.
func (e *Engine) ResumeFrom(runID, nodeID string) error {
	if e.IsHalted() {
		return errServerHalting
	}
	if e.isSessionRun(runID) {
		err := e.sessionDriver().Retry(context.Background(), runID, nodeID)
		if err == nil {
			e.signalDispatch()
		}
		return err
	}
	// Serialize with any other resume of this run so a double click can't spawn
	// two drivers; the second caller observes the already-running status below.
	unlock := e.lockResume(runID + ":resume")
	defer unlock()

	c, err := e.loadCtx(runID)
	if err != nil {
		return err
	}
	// Default to the best resume point when the caller omits nodeID.
	if nodeID == "" {
		nodeID = e.pickAutoResumeNode(runID)
		if nodeID == "" {
			var cnt int64
			e.db.Model(&models.StateRun{}).Where("run_id = ?", runID).Count(&cnt)
			if cnt == 0 {
				return apperr.New(http.StatusConflict, apperr.ResumeNoHistory, "the run has no node history to resume from", nil)
			}
			return apperr.New(http.StatusConflict, apperr.ResumeNoNode, "there is no node to resume", nil)
		}
	}
	// Only a terminated-but-retryable run, or a running run whose target node
	// failed (react sandbox setup), can be manually resumed. A queued run
	// already has (or will get) a driver; a completed run has nothing to retry;
	// a waiting_human run continues through its gate/react reply.
	switch c.run.Status {
	case models.RunStatusFailed, models.RunStatusCancelled:
	case models.RunStatusRunning:
		var sr models.StateRun
		if err := e.db.Where("run_id = ? AND node_id = ? AND status = ?", runID, nodeID, models.NodeRunStatusFailed).
			Order("iteration desc, id desc").First(&sr).Error; err != nil {
			return errResumeStatus(c.run.Status)
		}
	default:
		return errResumeStatus(c.run.Status)
	}
	if c.graph.FindNode(nodeID) == nil {
		return apperr.New(http.StatusBadRequest, apperr.ResumeNodeMissing, "node "+nodeID+" is not in this run's graph", map[string]any{"node": nodeID})
	}
	// Guard against a second concurrent driver. The previous execute() goroutine
	// may still be unwinding (finish/saveState/endExecute) after status flips to
	// failed — poll briefly rather than rejecting an immediate resume.
	// When Cancel left a zombie driver blocked inside RunAgent, the DB is already
	// terminal but execRuns stays set: force-clear the slot (generation bump) so
	// the operator can continue instead of being stuck on "正在执行中".
	if !e.waitExecIdle(runID) {
		if c.run.Status == models.RunStatusFailed || c.run.Status == models.RunStatusCancelled {
			log.Warn().Str("run_id", runID).Str("status", string(c.run.Status)).
				Msg("resume-from: force-clear zombie exec slot on terminal run")
			e.forceEndExecute(runID)
			e.finalizeActiveStateRuns(runID, c.run.Status)
			// Abort the blocked provider call so it cannot race the new driver
			// on node_complete (outcomes are keyed only by run+node).
			if ab, ok := e.provider.(runtime.RunAborter); ok {
				ab.AbortRun(runID)
			}
		} else {
			return apperr.New(http.StatusConflict, apperr.RunExecuting, "the run is executing", nil)
		}
	}
	// Restore the variable state as it was when the target node last started, so
	// the re-run sees exactly "当时的状态" instead of values that later nodes have
	// since mutated. Persisted to RunVariable so execute()'s fresh loadCtx picks
	// it up. Skipped for nodes with no recorded entry snapshot.
	if snap, ok := e.nodeStartVars(runID, nodeID); ok {
		e.restoreVars(c, snap)
	}
	// A cancelled/failed approve visit may have already delivered FirstMessage;
	// release the latch so the fresh visit opened by this resume can claim again.
	if c.run.FirstMessage != nil {
		e.releaseClarifyFirstMessageLatch(runID)
		c.run.FirstMessageDeliveredAt = nil
	}
	// Record the manual resume in the trace before handing off to admission.
	// The persisted Run.McpToken authorizes again as soon as the run leaves
	// its terminal status.
	e.appendTrace(c, models.TraceEntry{NodeID: nodeID, Event: models.TraceEventResume, Detail: c.runText(prompts.TraceResumed, nil)})
	log.Info().Str("run_id", runID).Str("node_id", nodeID).Str("transition", "resume-from").Msg("run resumed from node")

	// History only lists completed, failed, and cancelled. Write queued or
	// running before returning so the caller does not still observe a terminal
	// status. The driver itself still starts asynchronously once a slot is held.
	if !e.resumeAdmitted(runID, nodeID) {
		return apperr.New(http.StatusServiceUnavailable, apperr.ResumeAdmissionFailed, "the resumed run could not be admitted", nil)
	}
	return nil
}

// nodeStartVars returns the global-variable snapshot captured when a node's most
// recent execution started, or ok=false when there is none to restore (the node
// never ran, or the run predates the VarsBefore capture).
func (e *Engine) nodeStartVars(runID, nodeID string) (map[string]any, bool) {
	var sr models.StateRun
	if err := e.db.Where("run_id = ? AND node_id = ?", runID, nodeID).
		Order("iteration desc, id desc").First(&sr).Error; err != nil {
		return nil, false
	}
	if sr.VarsBefore == nil {
		return nil, false
	}
	return sr.VarsBefore, true
}

// restoreVars rewinds the run's variables (in memory + persisted) to a snapshot,
// so a resumed node re-runs against the exact state it had at that time. Values
// created by later nodes (not in the snapshot) are dropped; existing rows keep
// their declared Type and just have their value rewound.
func (e *Engine) restoreVars(c *execCtx, snap map[string]any) {
	c.vars = map[string]any{}
	for k, v := range snap {
		c.vars[k] = v
	}
	err := e.db.Transaction(func(tx *gorm.DB) error {
		names := make([]string, 0, len(snap))
		for k := range snap {
			names = append(names, k)
		}
		del := tx.Where("run_id = ?", c.run.ID)
		if len(names) > 0 {
			del = del.Where("name NOT IN ?", names)
		}
		if err := del.Delete(&models.RunVariable{}).Error; err != nil {
			return err
		}
		for k, v := range snap {
			var rv models.RunVariable
			if err := tx.Where("run_id = ? AND name = ?", c.run.ID, k).First(&rv).Error; err == nil {
				rv.Value = v
				if err := tx.Save(&rv).Error; err != nil {
					return err
				}
			} else if err := tx.Create(&models.RunVariable{RunID: c.run.ID, Name: k, Type: inferType(v), Value: v}).Error; err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		log.Error().Str("run_id", c.run.ID).Err(err).Msg("restore vars-at-that-time failed")
	}
}

// pickAutoResumeNode chooses the best node to resume when the caller omits
// nodeID. It tries, in order: the latest failed/cancelled StateRun, then the
// latest still-running StateRun (orphaned by an interrupt), then the latest
// StateRun of any status (re-run the last visited node).
func (e *Engine) pickAutoResumeNode(runID string) string {
	var sr models.StateRun
	if err := e.db.Where("run_id = ? AND status IN ?", runID, []models.NodeRunStatus{models.NodeRunStatusFailed, models.NodeRunStatusCancelled}).
		Order("iteration desc, id desc").First(&sr).Error; err == nil {
		return sr.NodeID
	}
	if err := e.db.Where("run_id = ? AND status = ?", runID, models.NodeRunStatusRunning).
		Order("iteration desc, id desc").First(&sr).Error; err == nil {
		return sr.NodeID
	}
	if err := e.db.Where("run_id = ?", runID).
		Order("iteration desc, id desc").First(&sr).Error; err == nil {
		return sr.NodeID
	}
	return ""
}

// waitExecIdle polls until no execute() goroutine is driving runID, or times out.
func (e *Engine) waitExecIdle(runID string) bool {
	deadline := time.Now().Add(2 * time.Second)
	for {
		if !e.isExecuting(runID) {
			return true
		}
		if time.Now().After(deadline) {
			return false
		}
		time.Sleep(5 * time.Millisecond)
	}
}

// isExecuting reports whether a run currently has an active FSM driver.
func (e *Engine) isExecuting(runID string) bool {
	e.execMu.Lock()
	defer e.execMu.Unlock()
	return e.execRuns[runID]
}

// Cancel marks a run cancelled.
func (e *Engine) Cancel(runID string) error {
	var run models.Run
	if err := e.db.First(&run, "id = ?", runID).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return fmt.Errorf("run not found")
		}
		return fmt.Errorf("load run: %w", err)
	}
	if run.ExecutionVersion == models.RunExecutionSession {
		return e.sessionDriver().Cancel(context.Background(), runID)
	}
	switch run.Status {
	case models.RunStatusCompleted:
		return fmt.Errorf("run already finished: %s", run.Status)
	case models.RunStatusFailed, models.RunStatusCancelled:
		// Idempotent heal: Cancel-during-agent can leave StateRuns "running" and
		// a zombie execRuns claim that blocks ResumeFrom. Re-finalize + drop the
		// slot so the operator can continue without restarting the server.
		e.finalizeActiveStateRuns(runID, run.Status)
		e.forceEndExecute(runID)
		if ab, ok := e.provider.(runtime.RunAborter); ok {
			ab.AbortRun(runID)
		}
		return nil
	case models.RunStatusUnknown, models.RunStatusQueued, models.RunStatusRunning, models.RunStatusWaitingHuman:
	}
	e.finish(runID, models.RunStatusCancelled)
	// Drop the in-memory driver claim immediately so ResumeFrom is not blocked
	// for the remainder of a long RunAgent call. The late driver observes the
	// terminal status and exits without routing; its endExecute is gen-guarded.
	e.forceEndExecute(runID)
	if run.FirstMessage != nil {
		e.releaseClarifyFirstMessageLatch(runID)
	}
	return nil
}

// jsonMsg builds a minimal WS notification frame. The fields are engine-owned
// identifiers (run/node ids), so no marshaling can fail — hence no error return.
func jsonMsg(typ, runID, nodeID string) []byte {
	b, _ := json.Marshal(struct {
		Type   string `json:"type"`
		RunID  string `json:"runId"`
		NodeID string `json:"nodeId"`
	}{typ, runID, nodeID})
	return b
}

func artifactEditMsg(runID, nodeID, name, previewArtifact string) []byte {
	b, _ := json.Marshal(struct {
		Type            string `json:"type"`
		RunID           string `json:"runId"`
		NodeID          string `json:"nodeId"`
		Name            string `json:"name,omitempty"`
		PreviewArtifact string `json:"previewArtifact,omitempty"`
	}{"artifact_edit", runID, nodeID, name, previewArtifact})
	return b
}

func errResumeStatus(status models.RunStatus) error {
	return apperr.New(http.StatusConflict, apperr.ResumeStatusInvalid, "a run in status "+string(status)+" cannot be resumed", map[string]any{"status": string(status)})
}
