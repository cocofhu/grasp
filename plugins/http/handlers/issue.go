package handlers

import (
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"

	apperr "github.com/cocofhu/grasp/kernel/errors"
	agentloopcodes "github.com/cocofhu/grasp/plugins/agent-loop/api/errcodes"
	previewapi "github.com/cocofhu/grasp/plugins/agent-loop/preview/api"
)

// createPreviewIssueBody is the request payload for CreatePreviewIssue.
type createPreviewIssueBody struct {
	Body     string                  `json:"body"`
	Selector string                  `json:"selector"`
	Port     int                     `json:"port"`
	Images   []previewapi.IssueImage `json:"images"`
}

// CreatePreviewIssue records feedback within the authenticated chat.
func (h *Handlers) CreatePreviewIssue(c *gin.Context) {
	if !h.previewSession(c) {
		return
	}
	sessionID := c.Param("id")

	if h.Issues == nil {
		writeError(c, apperr.New(http.StatusServiceUnavailable, agentloopcodes.PreviewFeedbackUnavailable, "preview feedback unavailable", nil))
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
		writeError(c, apperr.New(http.StatusBadRequest, agentloopcodes.FeedbackContentRequired, "body or images required", nil))
		return
	}
	issue, err := h.Issues.Create(sessionID, body.Body, strings.TrimSpace(body.Selector), body.Port, body.Images)
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, issue)
}

// ListPreviewIssues returns the issues reported against a session for the UI.
func (h *Handlers) ListPreviewIssues(c *gin.Context) {
	if !h.previewSession(c) {
		return
	}
	sessionID := c.Param("id")

	if h.Issues == nil {
		c.JSON(http.StatusOK, gin.H{"issues": []any{}})
		return
	}
	c.JSON(http.StatusOK, gin.H{"issues": h.Issues.ListBySession(sessionID)})
}

// DeletePreviewIssue hard-removes one reported issue (the user deletes their
// own feedback from the UI).
func (h *Handlers) DeletePreviewIssue(c *gin.Context) {
	if !h.previewSession(c) {
		return
	}
	if h.Issues == nil {
		writeError(c, apperr.New(http.StatusServiceUnavailable, agentloopcodes.PreviewFeedbackUnavailable, "preview feedback unavailable", nil))
		return
	}
	if err := h.Issues.Delete(c.Param("id"), c.Param("issueId")); err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"status": apiStatusOK})
}
