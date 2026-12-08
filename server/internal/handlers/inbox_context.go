package handlers

import (
	"net/http"
	"strconv"
	"strings"

	"github.com/cocofhu/grasp/internal/apperr"
	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/services"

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
	case services.InboxKindGate:
		h.inboxContextGate(c, runID, nodeID, iteration)
	case services.InboxKindClarify:
		h.inboxContextClarify(c, runID, nodeID, iteration)
	case services.InboxKindClarifyStarting:
		h.inboxContextStarting(c, run, nodeID, iteration)
	default:
		writeInboxLeftPending(c)
	}
}

// writeInboxLeftPending is the item leaving the inbox: HTTP 200 with
// pending:false so the browser does not log a failed fetch. The run missing
// and bad query params stay 404 and 400.
func writeInboxLeftPending(c *gin.Context) {
	c.JSON(http.StatusOK, gin.H{"pending": false})
}

func (h *Handlers) inboxContextGate(c *gin.Context, runID, gateNodeID string, iteration int) {
	run, ok := h.Runs.Get(runID)
	if !ok {
		writeError(c, errRunNotFound)
		return
	}
	arts := h.Arts.ByRun(c.Request.Context(), runID)
	artsDTO := make([]gin.H, 0, len(arts))
	for _, a := range arts {
		artsDTO = append(artsDTO, artifactMetaDTO(a))
	}

	gateNode := run.Graph.FindNode(gateNodeID)
	upstreamIDs := services.GateUpstreamNodeIDs(gateNode)
	slimExecs := h.Inbox.SlimNodeExecutions(runID, upstreamIDs)

	out := gin.H{
		"type":           "gate",
		"nodes":          graphNodesDTO(run.Graph, true),
		"edges":          graphEdgesDTO(run.Graph),
		"artifacts":      artsDTO,
		"nodeExecutions": slimExecs,
		"nodeRuns":       h.Inbox.NodeStatuses(runID),
	}
	// Gate DTO subset + reactSessions for Inbox hard-refresh seed-then-live
	// (parity with runDetailDTO / clarify inbox-context).
	if g, ok := h.Runs.PendingGate(runID); ok && g.NodeID == gateNodeID {
		gateDTO := gin.H{
			"runId": g.RunID, "nodeId": g.NodeID, "iteration": g.Iteration,
			"workflowId": g.WorkflowID, "workflowName": g.WorkflowName,
			"title": g.Title, "bodyMd": g.BodyMd, "actions": g.Actions, "form": g.Form,
			"upstreamNodeId": g.UpstreamNodeID, "upstreamIteration": g.UpstreamIteration,
			"requestedAt": g.RequestedAt,
		}
		if h.Eng != nil {
			if pid, alive := h.Eng.GateReactInfo(runID, g.NodeID); pid != "" {
				gateDTO["reactUpstreamNodeId"] = pid
				gateDTO["reactSessionAlive"] = alive
			}
		}
		out["gate"] = gateDTO
	}
	if h.Eng != nil {
		projectReviewSessionsDTO(out, h.Eng, runID)
	}
	c.JSON(http.StatusOK, out)
}

// inboxContextStarting serves the clarify context of a booting clarify node:
// same shape as a normal clarify context but with an empty transcript and
// starting=true, so the inbox detail pane can render the boot loader.
func (h *Handlers) inboxContextStarting(c *gin.Context, run models.Run, nodeID string, iteration int) {
	clarify := gin.H{
		"nodeId":    nodeID,
		"iteration": iteration,
		"turns":     []models.ReactMessage{},
		"done":      false,
		"label":     services.ClarifyLabel(run.Graph, nodeID),
		"starting":  true,
	}
	// The launcher's opening message waits for the agent; the inbox shows it as queued.
	if m := run.FirstMessage; m != nil && strings.TrimSpace(m.Text) != "" {
		clarify["firstMessage"] = strings.TrimSpace(m.Text)
	}
	c.JSON(http.StatusOK, gin.H{
		"type":           "clarify",
		"status":         run.Status,
		"nodes":          graphNodesDTO(run.Graph, true),
		"edges":          graphEdgesDTO(run.Graph),
		"artifacts":      []gin.H{},
		"nodeExecutions": map[string][]map[string]any{},
		"nodeRuns":       h.Inbox.NodeStatuses(run.ID),
		"clarify":        clarify,
	})
}

func (h *Handlers) inboxContextClarify(c *gin.Context, runID, nodeID string, iteration int) {
	conv, run, ok := h.Inbox.ClarifyContext(runID, nodeID, iteration)
	if !ok {
		writeError(c, apperr.New(http.StatusNotFound, apperr.DialogueNotFound, "The conversation for this node and visit was not found", nil))
		return
	}
	arts := h.Arts.ByRun(c.Request.Context(), runID)
	artsDTO := make([]gin.H, 0, len(arts))
	for _, a := range arts {
		artsDTO = append(artsDTO, artifactMetaDTO(a))
	}

	clarifyNode := run.Graph.FindNode(nodeID)
	slimIDs := services.ClarifySlimNodeIDs(clarifyNode, nodeID, arts)
	slimExecs := h.Inbox.SlimNodeExecutions(runID, slimIDs)

	clarify := gin.H{
		"nodeId":    conv.NodeID,
		"iteration": conv.Iteration,
		"turns":     models.WithReplyOutcomes(conv.Turns()),
		"done":      conv.Done,
		"label":     services.ClarifyLabel(run.Graph, conv.NodeID),
	}
	if name := strings.TrimSpace(conv.PreviewArtifact); name != "" {
		clarify["previewArtifact"] = name
	}
	if conv.Takeover {
		// Same fields as clarifyByNode[nodeId] on the run detail.
		clarify["takeover"] = true
		k := visitKeyOf(conv.NodeID, conv.Iteration)
		if t := h.visitTasks(run, h.Runs.TaskStates(runID), map[string]bool{k: true})[k]; t != "" {
			clarify["task"] = t
		}
	}
	putReactModelChoice(clarify, conv)
	out := gin.H{
		"type":           "clarify",
		"status":         run.Status,
		"nodes":          graphNodesDTO(run.Graph, true),
		"edges":          graphEdgesDTO(run.Graph),
		"artifacts":      artsDTO,
		"nodeExecutions": slimExecs,
		"nodeRuns":       h.Inbox.NodeStatuses(runID),
		"clarify":        clarify,
	}
	// Authoritative busy/queue for GatesInbox refresh-resume (parity with runDetailDTO).
	if h.Eng != nil {
		projectReviewSessionsDTO(out, h.Eng, runID)
	}
	c.JSON(http.StatusOK, out)
}
