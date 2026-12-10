package engine

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/cocofhu/grasp/internal/apperr"
	"github.com/cocofhu/grasp/internal/lang"
	"github.com/cocofhu/grasp/internal/mcp"
	"github.com/cocofhu/grasp/internal/models"
	gatenode "github.com/cocofhu/grasp/internal/models/nodereg"
	"github.com/cocofhu/grasp/internal/nodereg"
	"github.com/cocofhu/grasp/internal/prompts"
	"github.com/cocofhu/grasp/internal/runtime"

	"github.com/rs/zerolog/log"
)

var ErrUpstreamSessionGone = apperr.New(http.StatusConflict, apperr.ReviewSessionUnavailable, "the upstream session no longer exists; send it back with a cold restart instead", nil)

// hasDownstreamReactGate reports whether some approval gate reachable forward of
// this producer node binds its product as the primary upstream — in which case
// the producer's sandbox session must be kept alive so the gate can issue a
// ReAct reject against it.
func (e *Engine) hasDownstreamReactGate(c *execCtx, node *models.Node) bool {
	if node == nil {
		return false
	}
	visited := map[string]bool{node.ID: true}
	queue := []string{node.ID}
	for len(queue) > 0 {
		cur := queue[0]
		queue = queue[1:]
		for _, ed := range c.graph.OutEdges(cur) {
			if visited[ed.Target] {
				continue
			}
			visited[ed.Target] = true
			gn := c.graph.FindNode(ed.Target)
			if gn == nil {
				continue
			}
			if gn.Type == models.NodeTypeHumanGate && e.gateProducerNodeID(c, gn) == node.ID {
				return true
			}
			queue = append(queue, ed.Target)
		}
	}
	return false
}

// gateProducerNodeID resolves the upstream producer node whose product an
// approval gate reviews (and whose parked session a ReAct reject edits): the
// primary upstream node bound by the human_gate body template.
//
// Returns "" when it cannot be resolved.
func (e *Engine) gateProducerNodeID(_ *execCtx, gate *models.Node) string {
	if gate.Type != models.NodeTypeHumanGate {
		return ""
	}
	return gatenode.GatePrimaryUpstreamNodeID(gate)
}

// enterReview seeds a review ReactConversation (agent turn = product summary +
// review instruction) for this visit and returns a paused outcome so the run
// waits for human input. Idempotent per iteration: a conversation already open
// for this visit is reused. Marks the run's review phase so MCP ask_question is
// permitted and set_*/get_* stay authorized across turns.
func (e *Engine) enterReview(c *execCtx, node *models.Node, completed nodeOutcome) nodeOutcome {
	l := node.EffectiveLanguage()
	iter := c.iter[node.ID]
	var conv models.ReactConversation
	err := e.db.Where("run_id = ? AND node_id = ? AND iteration = ?", c.run.ID, node.ID, iter).First(&conv).Error
	if err == nil {
		// Already seeded (defensive): keep paused unless already concluded.
		if conv.Done {
			return completed
		}
		e.host.SetActiveReview(c.run.ID, true)
		// Carry completed.usage so saveState still merges production-phase tokens
		// onto this StateRun (nil usage would leave the timeline as "—").
		return nodeOutcome{status: models.NodeRunStatusPaused, outputMd: prompts.Text(l, prompts.EngineReviewWaiting, nil),
			outputs: completed.outputs, events: completed.events, usage: completed.usage, usageByModel: completed.usageByModel, execution: completed.execution}
	}
	summary := e.reviewSummaryMarkdown(c, node)
	conv = models.ReactConversation{RunID: c.run.ID, NodeID: node.ID, Iteration: iter, Done: false,
		Messages: []models.ReactMessage{{Role: models.ReactMessageRoleAgent, Text: summary, At: time.Now().Format(time.RFC3339)}}}
	logDB(e.db.Create(&conv), c.run.ID, "seed review conversation")
	e.host.SetActiveReview(c.run.ID, true)
	log.Info().Str("run_id", c.run.ID).Str("node_id", node.ID).Msg("entered post-run ReAct review phase")
	return nodeOutcome{status: models.NodeRunStatusPaused, outputMd: prompts.Text(l, prompts.EngineReviewWaiting, nil),
		outputs: completed.outputs, events: completed.events, usage: completed.usage, usageByModel: completed.usageByModel, execution: completed.execution}
}

// reviewSummaryMarkdown renders the node's products as the opening review turn.
func (e *Engine) reviewSummaryMarkdown(c *execCtx, node *models.Node) string {
	l := node.EffectiveLanguage()
	var parts []string
	for _, sc := range nodereg.DeclaredSchemas(node.Caps) {
		content, ok := e.artifactDeliveredThisVisit(c, node, sc.ArtifactName)
		if !ok {
			continue
		}
		switch {
		case sc.Name == models.SchemaPage:
			parts = append(parts, prompts.Text(l, prompts.EngineReviewPageReady, prompts.Args{"Page": mcp.PageArtifactName}))
		case sc.Render != nil:
			parts = append(parts, sc.Render(node.EffectiveLanguage(), content))
		}
	}
	if node.Caps.CanPreview() {
		parts = append(parts, prompts.Text(l, prompts.EngineReviewPreviewHint, nil))
	}
	body := strings.TrimSpace(strings.Join(parts, "\n\n"))
	if body == "" {
		body = prompts.Text(l, prompts.EngineReviewProductsReady, nil)
	}
	return prompts.Text(l, prompts.EngineReviewOpening, prompts.Args{"Body": body})
}

// isReviewNode reports whether a node uses the post-run ReAct review path.
func isReviewNode(node *models.Node) bool {
	return node != nil && node.Caps.ReviewEnabled()
}

// reviewReply ends a post-run review dialogue when force=true: the agent
// finalizes its products against the transcript (and leaves node_complete),
// then finishNode commits, refreshes the handoff, judges and routes — or
// reopens the dialogue when the revised result fails its checks.
// Non-force revise turns are handled by EnqueueReviewTurnAs / pumpReviewSession
// (platform FIFO + turn_begin materialization). The caller (ReactReply) already
// appended the human turn to conv and holds the per-conversation lock.
func (e *Engine) reviewReply(c *execCtx, node *models.Node, conv *models.ReactConversation, human string, images []models.PromptImage, force bool) error {
	runID, nodeID := c.run.ID, node.ID
	_ = human
	_ = images
	req := e.nodeReq(c, node) // SetActiveNode + KeepAliveForReview (no ClearOutcome)
	e.host.SetActiveReview(runID, true)

	if !force {
		return errors.New("internal: review non-force must use EnqueueReviewTurnAs")
	}

	// Leave the pending inbox immediately (same as clarify force /
	// ResumeGate); finishNode rolls Done back when the result fails its
	// checks so the item re-enters the inbox. The human turn is already
	// persisted and the ready-gate enforced by ReactReply.
	conv.Done = true
	logDB(e.db.Save(conv), runID, "confirm leave pending (review force)")
	// Same window as clarify force: the wrap-up has not finished, so record
	// a unique automatic successor before this function routes.
	e.notePendingAuto(c, node)

	if rp, ok := e.provider.(runtime.ReviewProvider); ok && rp.HasLiveSession(runID, nodeID) {
		// Best effort: a failed finalize turn keeps the products as they are
		// and finishNode still judges them.
		t := rp.ReviseInPlace(context.Background(), req, conv.Messages, prompts.Text(req.Language, prompts.ContractReviewConfirmFinalize, nil), nil)
		agentMsg := models.ReactMessage{Role: models.ReactMessageRoleAgent, Text: t.Msg, At: time.Now().Format(time.RFC3339), OpID: t.OpID,
			Tools: models.ToolsFromEvents(t.Events), Parts: models.PartsForReply(t.Events, t.Msg)}
		applyReplyMetadata(&agentMsg, t)
		if t.Err != nil {
			log.Warn().Err(t.Err).Str("run_id", runID).Str("node_id", nodeID).Msg("review confirm finalize turn failed")
			agentMsg = models.ReactMessage{}
		} else if strings.TrimSpace(t.Msg) != "" {
			conv.Messages = append(conv.Messages, agentMsg)
			logDB(e.db.Save(conv), runID, "save review confirm finalize")
		}
		e.flushMcpCalls(runID, nodeID)
		e.flushTokenUsage(runID, nodeID, t.Usage, t.UsageByModel)
	}

	r := e.finishNode(c, node, nodeOutcome{status: models.NodeRunStatusCompleted, result: &runtime.NodeResult{}},
		finishOpts{trigger: triggerConfirm, retire: true, conv: conv, resumeDetail: prompts.TraceReviewDone})
	if r.reopen != nil {
		return r.reopen
	}
	if e.shareRevoker != nil {
		e.shareRevoker.RevokeUnusedForGate(e.db.Statement.Context, runID, nodeID, conv.Iteration)
	}
	e.host.SetActiveReview(runID, false)
	if r.next != "" {
		go e.resumeAdmitted(runID, r.next)
	}
	return nil
}

// GateReactRevise enqueues a ReAct reject-and-annotate from a pending approval
// gate onto the upstream producer's review session controller (same FIFO /
// Cancel surface as node-inline ReactReply). Returns immediately after enqueue;
// the pump persists turns, refreshes gate BodyMd, and keeps the gate pending.
// Requires the upstream session to be alive; otherwise the caller should fall
// back to a normal reject.
func (e *Engine) GateReactRevise(runID, gateNodeID, text string, images []models.PromptImage, annotations []models.ReactAnnotation) error {
	return e.GateReactReviseAs("", runID, gateNodeID, text, images, annotations)
}

// GateReactReviseAs is GateReactRevise sent by owner (a pagebridge owner id).
func (e *Engine) GateReactReviseAs(owner, runID, gateNodeID, text string, images []models.PromptImage, annotations []models.ReactAnnotation) error {
	return e.GateReactReviseIDAs(owner, runID, gateNodeID, "", text, images, annotations)
}

// GateReactReviseIDAs is GateReactReviseAs carrying the sender's optional
// clientMessageID with the queued turn.
func (e *Engine) GateReactReviseIDAs(owner, runID, gateNodeID, clientMessageID, text string, images []models.PromptImage, annotations []models.ReactAnnotation, refs ...models.MessageReference) error {
	if e.IsHalted() {
		return errServerHalting
	}
	c, _, gateNode, err := e.loadPendingGate(runID, gateNodeID)
	if err != nil {
		return err
	}
	producerID := e.gateProducerNodeID(c, gateNode)
	if producerID == "" {
		return apperr.New(http.StatusConflict, apperr.ReviewProducerUnknown, "the upstream producer node cannot be found", nil)
	}
	if c.graph.FindNode(producerID) == nil {
		return errReviewProducerMissing
	}
	rp, ok := e.provider.(runtime.ReviewProvider)
	if !ok || !rp.HasLiveSession(runID, producerID) {
		return ErrUpstreamSessionGone
	}
	_, err = e.enqueueReactTurn(runID, producerID, text, images, annotations, "gate", gateNodeID, models.ConversationKindReview, false, owner, false, clientMessageID, refs...)
	return err
}

// GateReactInfo resolves a gate's upstream producer node and whether its review
// session is still alive (so the UI can decide to offer the ReAct reject entry).
func (e *Engine) GateReactInfo(runID, gateNodeID string) (producerID string, alive bool) {
	c, err := e.loadCtx(runID)
	if err != nil {
		return "", false
	}
	gn := c.graph.FindNode(gateNodeID)
	if gn == nil {
		return "", false
	}
	producerID = e.gateProducerNodeID(c, gn)
	if producerID == "" {
		return "", false
	}
	if rp, ok := e.provider.(runtime.ReviewProvider); ok {
		alive = rp.HasLiveSession(runID, producerID)
	}
	return producerID, alive
}

// retireGateUpstreamSession releases the parked review session of a gate's
// upstream producer once the gate is resolved (approve/select/reject decided).
// Gate-ReAct edits are committed and the handoff refreshed first, so neither
// is dropped with the sandbox.
func (e *Engine) retireGateUpstreamSession(c *execCtx, gateNode *models.Node) {
	rp, ok := e.provider.(runtime.ReviewProvider)
	if !ok {
		return
	}
	producerID := e.gateProducerNodeID(c, gateNode)
	if producerID == "" {
		return
	}
	if producer := c.graph.FindNode(producerID); producer != nil {
		// The producer's execution already routed into the gate; its git and
		// handoff steps still run before the session goes, and a refreshed
		// handoff is written back onto the producer's execution.
		e.stepGit(c, producer, nil)
		oc, _ := e.stepHandoff(c, producer, nodeOutcome{status: models.NodeRunStatusCompleted, result: &runtime.NodeResult{}}, true, nil)
		if oc.result != nil {
			e.writeBackHandoff(c, producer, oc.result.Outputs)
		}
	}
	rp.RetireSession(c.run.ID, producerID)
}

// refreshProducerOutputs re-derives a producer node's outputs from its (edited)
// product and persists them onto the bound iteration's StateRun (completed or
// waiting_human during post-run review), so downstream {{nodes.<id>.outputs.*}}
// interpolation and UI snapshots reflect the live product.
// On finalize failure (e.g. missing page.html) this is a no-op — prior outputs
// are left intact.
func (e *Engine) refreshProducerOutputs(c *execCtx, producer *models.Node) {
	oc := e.finalizeAgent(c, producer, runtime.NodeResult{})
	if oc.status != models.NodeRunStatusCompleted || oc.outputs == nil {
		return
	}
	// Revise refreshes rebuild the outputs from the product; keep the handoff
	// the node left at node_complete so a refresh does not clear the交接.
	e.retainHandoff(c, producer, &oc)
	c.nodeOutputs[producer.ID] = oc.outputs
	iter := c.iter[producer.ID]
	var sr models.StateRun
	q := e.db.Where("run_id = ? AND node_id = ?", c.run.ID, producer.ID)
	if iter > 0 {
		q = q.Where("iteration = ?", iter)
	} else {
		q = q.Order("iteration desc, id desc")
	}
	if err := q.First(&sr).Error; err != nil {
		return
	}
	// Never revive or rewrite terminal failure/cancel rows.
	if sr.Status == models.NodeRunStatusFailed || sr.Status == models.NodeRunStatusCancelled {
		return
	}
	sr.Outputs = oc.outputs
	logDB(e.db.Omit(stateRunTakeoverCols...).Save(&sr), c.run.ID, "refresh producer outputs after revise")
}

// refreshPendingGatesForProducer re-interpolates BodyMd for unresolved gates
// whose upstream pointer (or primary product) binds to producerID, then notifies
// UI subscribers. Mirrors the gate-body refresh in GateReactRevise / SaveGateArtifact.
func (e *Engine) refreshPendingGatesForProducer(c *execCtx, producerID string) {
	var gates []models.Gate
	if err := e.db.Where("run_id = ? AND resolved = ?", c.run.ID, false).Find(&gates).Error; err != nil {
		return
	}
	c2, err2 := e.loadCtx(c.run.ID)
	if err2 != nil {
		log.Warn().Err(err2).Str("run_id", c.run.ID).Str("producer", producerID).
			Msg("reload ctx after revise failed; pending gate bodies not refreshed")
		return
	}
	for i := range gates {
		gate := &gates[i]
		gateNode := c2.graph.FindNode(gate.NodeID)
		if gateNode == nil {
			continue
		}
		if !gateBindsProducer(gate, gateNode, producerID) {
			continue
		}
		if bt, _ := gateNode.Config["body_template"].(string); strings.TrimSpace(bt) != "" {
			gate.BodyMd = e.interpolate(c2, bt)
			logDB(e.db.Save(gate), c.run.ID, "refresh gate body after producer revise")
		}
		e.broker.Publish(c.run.ID, jsonMsg("artifact_edit", c.run.ID, gate.NodeID))
	}
}

// gateBindsProducer reports whether a pending gate's upstream pointer or primary
// product list references producerID.
func gateBindsProducer(gate *models.Gate, gateNode *models.Node, producerID string) bool {
	if gate.UpstreamNodeID == producerID {
		return true
	}
	for _, p := range gatenode.GatePrimaryProducts(gateNode, nil) {
		if p.NodeID == producerID {
			return true
		}
	}
	return false
}

// renderReviewHuman folds review annotations into the human instruction text
// sent to the agent, so the agent edits exactly the cited fields/elements.
func renderReviewHuman(l lang.Tag, text string, anns []models.ReactAnnotation) string {
	return models.RenderAnnotatedPrompt(l, text, anns)
}
