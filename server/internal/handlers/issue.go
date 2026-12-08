package handlers

import (
	"net/http"
	"strings"

	registryapi "github.com/cocofhu/grasp/internal/preview/api"

	"github.com/cocofhu/grasp/internal/apperr"

	"github.com/gin-gonic/gin"
)

// createPreviewIssueBody is the request payload for CreatePreviewIssue.
type createPreviewIssueBody struct {
	Body     string                   `json:"body"`
	Selector string                   `json:"selector"`
	Port     int                      `json:"port"`
	Images   []registryapi.IssueImage `json:"images"`
}

// CreatePreviewIssue records a human-reported problem against a preview-capable
// node from the UI feedback chat. It is one-way feedback: the engine snapshots
// the issues into the preview_issues run variable at gate resume so a
// downstream node consumes them via {{vars.preview_issues}}.
func (h *Handlers) CreatePreviewIssue(c *gin.Context) {
	runID := c.Param("id")
	nodeID := c.Param("nodeId")
	if h.Issues == nil {
		writeError(c, apperr.New(http.StatusServiceUnavailable, apperr.PreviewFeedbackUnavailable, "preview feedback unavailable", nil))
		return
	}
	var body createPreviewIssueBody
	if err := c.ShouldBindJSON(&body); err != nil {
		writeError(c, errInvalidRequestBody)
		return
	}
	body.Body = strings.TrimSpace(body.Body)
	// The UI lets a reviewer submit a screenshot-only report (no text), so accept
	// the issue as long as it carries either a body or at least one image.
	if body.Body == "" && len(body.Images) == 0 {
		writeError(c, apperr.New(http.StatusBadRequest, apperr.FeedbackContentRequired, "body or images required", nil))
		return
	}
	issue, err := h.Issues.Create(runID, nodeID, body.Body, strings.TrimSpace(body.Selector), body.Port, body.Images)
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, issue)
}

// ListPreviewIssues returns the issues reported against a run/node for the UI.
func (h *Handlers) ListPreviewIssues(c *gin.Context) {
	runID := c.Param("id")
	nodeID := c.Param("nodeId")
	if h.Issues == nil {
		c.JSON(http.StatusOK, gin.H{"issues": []any{}})
		return
	}
	c.JSON(http.StatusOK, gin.H{"issues": h.Issues.ListByRunNode(runID, nodeID)})
}

// DeletePreviewIssue hard-removes one reported issue (the user deletes their
// own feedback from the UI).
func (h *Handlers) DeletePreviewIssue(c *gin.Context) {
	if h.Issues == nil {
		writeError(c, apperr.New(http.StatusServiceUnavailable, apperr.PreviewFeedbackUnavailable, "preview feedback unavailable", nil))
		return
	}
	if err := h.Issues.Delete(c.Param("id"), c.Param("nodeId"), c.Param("issueId")); err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"status": apiStatusOK})
}
