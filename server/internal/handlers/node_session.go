package handlers

import (
	"errors"
	"net/http"
	"strconv"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"

	"github.com/cocofhu/grasp/internal/apperr"
	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/prompts"
	refapi "github.com/cocofhu/grasp/internal/reference/api"
)

type nodeReplyBody struct {
	Text   string               `json:"text"`
	Images []models.PromptImage `json:"images"`
	// Annotations are precise field/element references (JSON path or DOM
	// selector + note) the human attached to this review turn.
	Annotations []models.ReactAnnotation `json:"annotations"`
	// Force asks the Agent to finish the current visit.
	Force           bool   `json:"force"`
	AbortRunning    bool   `json:"abortRunning"`
	ClientMessageID string `json:"clientMessageId"`
	// References are the sender's @ picks, validated before the turn is queued.
	References []refapi.ReferenceInput `json:"references"`
}

// validClientMessageID accepts "" (absent) or a UUID.
func validClientMessageID(id string) bool {
	if id == "" {
		return true
	}
	_, err := uuid.Parse(id)
	return err == nil && len(id) <= 64
}

func (h *Handlers) NodeReply(c *gin.Context) {
	var b nodeReplyBody
	if err := c.ShouldBindJSON(&b); err != nil {
		writeError(c, errInvalidRequestBody)
		return
	}
	if !validClientMessageID(b.ClientMessageID) {
		writeError(c, apperr.New(http.StatusBadRequest, apperr.ClientMessageIDInvalid, "clientMessageId must be a UUID", nil))
		return
	}
	var visitID uint
	if header := c.GetHeader("X-Workflow-Visit"); header != "" {
		value, err := strconv.ParseUint(header, 10, strconv.IntSize)
		if err != nil || value == 0 {
			writeErrorStatus(c, http.StatusConflict, prompts.NewError(prompts.SessionFlowVisitChanged, nil))
			return
		}
		visitID = uint(value)
	}
	if b.Force && b.ClientMessageID != "" {
		b.ClientMessageID = uuid.MustParse(b.ClientMessageID).String()
	}
	runID, nodeID := c.Param("id"), c.Param("nodeId")
	refs, ok := h.prepareRunReferences(c, runID, nodeID, b.References)
	if !ok {
		return
	}
	if err := h.Eng.ReplyToVisit(visitID, runID, nodeID, b.ClientMessageID, b.Text, b.Images, b.Annotations, refs, b.Force, b.AbortRunning); err != nil {
		writeWorkflowReplyError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"status": string(models.NodeTurnStatusOK)})
}

// The visit can change between authorizing either reply endpoint and
// committing the input. Return the same conflict as a stale visit header.
func writeWorkflowReplyError(c *gin.Context, err error) {
	var changed *prompts.Error
	status := http.StatusBadRequest
	if errors.As(err, &changed) && changed.Key == prompts.SessionFlowVisitChanged {
		status = http.StatusConflict
	}
	writeErrorStatus(c, status, err)
}

// NodeCancel interrupts the active turn without discarding pending messages.
func (h *Handlers) NodeCancel(c *gin.Context) {
	if err := h.Eng.CancelClarifyTurn(c.Param("id"), c.Param("nodeId")); err != nil {
		writeErrorStatus(c, http.StatusBadRequest, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"status": string(models.NodeTurnStatusOK)})
}
