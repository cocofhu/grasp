package handlers

import (
	"net/http"
	"strconv"
	"strings"

	"github.com/cocofhu/grasp/internal/apperr"
	artifactapi "github.com/cocofhu/grasp/internal/artifact/api"
	"github.com/cocofhu/grasp/internal/handlers/internal/runview"
	"github.com/cocofhu/grasp/internal/inbox"
	inboxhttpapi "github.com/cocofhu/grasp/internal/inbox/httpapi"
	"github.com/cocofhu/grasp/internal/models"

	"github.com/gin-gonic/gin"
)

// RunInboxContext returns gate or clarify approval context for a pending inbox
// item (GET /api/runs/:id/nodes/:nodeId/context?iteration=).
func (h *Handlers) RunInboxContext(c *gin.Context) {
	runID := c.Param("id")
	nodeID := strings.TrimSpace(c.Param("nodeId"))
	if nodeID == "" {
		nodeID = strings.TrimSpace(c.Query("nodeId"))
	}
	iterStr := c.Query("iteration")
	if nodeID == "" || iterStr == "" {
		writeError(c, apperr.New(http.StatusBadRequest, apperr.NodeIterationRequired, "nodeId and iteration are required", nil))
		return
	}
	iteration, err := strconv.Atoi(iterStr)
	if err != nil || iteration < 1 {
		writeError(c, apperr.New(http.StatusBadRequest, apperr.IterationInvalid, "iteration must be a positive integer", nil))
		return
	}
	run, ok := h.Runs.Get(runID)
	if !ok {
		writeError(c, errRunNotFound)
		return
	}

	kind, ok := h.Inbox.InboxContextKind(runID, nodeID, iteration)
	if !ok {
		writeInboxLeftPending(c)
		return
	}

	switch kind {
	case inbox.InboxKindGate:
		h.inboxContextGate(c, runID, nodeID, iteration)
	case inbox.InboxKindClarify:
		h.inboxContextClarify(c, runID, nodeID, iteration)
	case inbox.InboxKindClarifyStarting:
		h.inboxContextStarting(c, run, nodeID, iteration)
	default:
		writeInboxLeftPending(c)
	}
}

// writeInboxLeftPending is the item leaving the inbox: HTTP 200 with
// pending:false so the browser does not log a failed fetch. The run missing
// and bad query params stay 404 and 400.
func writeInboxLeftPending(c *gin.Context) {
	c.JSON(http.StatusOK, inboxhttpapi.LeftPending{})
}

func (h *Handlers) inboxContextGate(c *gin.Context, runID, gateNodeID string, iteration int) {
	run, ok := h.Runs.Get(runID)
	if !ok {
		writeError(c, errRunNotFound)
		return
	}
	arts := h.Arts.ByRun(c.Request.Context(), runID)
	gateNode := run.Graph.FindNode(gateNodeID)
	upstreamIDs := inbox.GateUpstreamNodeIDs(gateNode)
	slimExecs := h.Inbox.SlimNodeExecutions(runID, upstreamIDs)

	out := inboxhttpapi.GateContext{
		Type: models.InboxItemTypeGate,
		NodeContext: inboxhttpapi.NodeContext{
			Nodes: runview.GraphNodes(run.Graph, true), Edges: runview.GraphEdges(run.Graph),
			Artifacts: inboxArtifactsDTO(arts), NodeExecutions: slimExecs,
			NodeRuns: h.Inbox.NodeStatuses(runID),
		},
	}
	// Gate DTO subset + reactSessions for Inbox hard-refresh seed-then-live
	// (parity with runDetailDTO / clarify inbox-context).
	if g, ok := h.Runs.PendingGateDetail(runID); ok && g.NodeID == gateNodeID {
		out.Gate = &inboxhttpapi.Gate{
			RunID: g.RunID, NodeID: g.NodeID, Iteration: g.Iteration,
			WorkflowID: g.WorkflowID, WorkflowName: g.WorkflowName,
			Title: g.Title, BodyMd: g.BodyMd, Actions: g.Actions, Form: g.Form,
			UpstreamNodeID: g.UpstreamNodeID, UpstreamIteration: g.UpstreamIteration,
			RequestedAt: g.RequestedAt,
		}
		if h.Eng != nil {
			if pid, alive := h.Eng.GateReactInfo(runID, g.NodeID); pid != "" {
				out.Gate.GateReviewSession = &inboxhttpapi.GateReviewSession{ReactUpstreamNodeID: pid, ReactSessionAlive: alive}
			}
		}
	}
	if h.Eng != nil {
		out.ReviewSessions = reviewSessionsPayload(h.Eng, runID)
	}
	c.JSON(http.StatusOK, out)
}

// inboxContextStarting serves the clarify context of a booting clarify node:
// same shape as a normal clarify context but with an empty transcript and
// starting=true, so the inbox detail pane can render the boot loader.
func (h *Handlers) inboxContextStarting(c *gin.Context, run models.Run, nodeID string, iteration int) {
	clarify := inboxhttpapi.Clarify{
		NodeID: nodeID, Iteration: iteration, Turns: []models.ReactMessage{},
		Label: inbox.ClarifyLabel(run.Graph, nodeID), Starting: true,
	}
	// The launcher's opening message waits for the agent; the inbox shows it as queued.
	if m := run.FirstMessage; m != nil {
		clarify.FirstMessage = strings.TrimSpace(m.Text)
	}
	c.JSON(http.StatusOK, inboxhttpapi.ClarifyContext{
		Type: models.InboxItemTypeClarify, Status: run.Status, Clarify: clarify,
		NodeContext: inboxhttpapi.NodeContext{
			Nodes: runview.GraphNodes(run.Graph, true), Edges: runview.GraphEdges(run.Graph),
			Artifacts: []gin.H{}, NodeExecutions: map[string][]map[string]any{},
			NodeRuns: h.Inbox.NodeStatuses(run.ID),
		},
	})
}

func (h *Handlers) inboxContextClarify(c *gin.Context, runID, nodeID string, iteration int) {
	conv, run, ok := h.Runs.InboxClarifyContext(runID, nodeID, iteration)
	if !ok {
		writeError(c, apperr.New(http.StatusNotFound, apperr.DialogueNotFound, "The conversation for this node and visit was not found", nil))
		return
	}
	arts := h.Arts.ByRun(c.Request.Context(), runID)
	clarifyNode := run.Graph.FindNode(nodeID)
	slimIDs := inbox.ClarifySlimNodeIDs(clarifyNode, nodeID, arts)
	slimExecs := h.Inbox.SlimNodeExecutions(runID, slimIDs)

	clarify := inboxhttpapi.Clarify{
		NodeID: conv.NodeID, Iteration: conv.Iteration, Turns: models.WithReplyOutcomes(conv.Turns()),
		Done: conv.Done, Label: inbox.ClarifyLabel(run.Graph, conv.NodeID),
		PreviewArtifact: strings.TrimSpace(conv.PreviewArtifact), Takeover: conv.Takeover,
		ModelChoice: inboxhttpapi.ConversationModelChoice(conv),
	}
	if conv.Takeover {
		// Same fields as clarifyByNode[nodeId] on the run detail.
		k := visitKeyOf(conv.NodeID, conv.Iteration)
		clarify.Task = h.visitTasks(run, h.Runs.TaskStates(runID), map[string]bool{k: true})[k]
	}
	out := inboxhttpapi.ClarifyContext{
		Type: models.InboxItemTypeClarify, Status: run.Status, Clarify: clarify,
		NodeContext: inboxhttpapi.NodeContext{
			Nodes: runview.GraphNodes(run.Graph, true), Edges: runview.GraphEdges(run.Graph),
			Artifacts: inboxArtifactsDTO(arts), NodeExecutions: slimExecs,
			NodeRuns: h.Inbox.NodeStatuses(runID),
		},
	}
	// Authoritative busy/queue for GatesInbox refresh-resume (parity with runDetailDTO).
	if h.Eng != nil {
		out.ReviewSessions = reviewSessionsPayload(h.Eng, runID)
	}
	c.JSON(http.StatusOK, out)
}

func inboxArtifactsDTO(artifacts []artifactapi.Artifact) []gin.H {
	out := make([]gin.H, 0, len(artifacts))
	for _, artifact := range artifacts {
		out = append(out, artifactMetaDTO(artifact))
	}
	return out
}
