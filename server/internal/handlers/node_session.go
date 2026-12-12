package handlers

import (
	"net/http"

	"github.com/cocofhu/grasp/internal/apperr"
	"github.com/cocofhu/grasp/internal/models"
	refapi "github.com/cocofhu/grasp/internal/reference/api"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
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
	runID, nodeID := c.Param("id"), c.Param("nodeId")
	refs, ok := h.prepareRunReferences(c, runID, nodeID, b.References)
	if !ok {
		return
	}
	if err := h.Eng.Reply(runID, nodeID, b.ClientMessageID, b.Text, b.Images, b.Annotations, refs, b.Force, b.AbortRunning); err != nil {
		writeErrorStatus(c, http.StatusBadRequest, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"status": string(models.NodeTurnStatusOK)})
}

// NodeCancel interrupts the active turn without discarding pending messages.
func (h *Handlers) NodeCancel(c *gin.Context) {
	if err := h.Eng.CancelClarifyTurn(c.Param("id"), c.Param("nodeId")); err != nil {
		writeErrorStatus(c, http.StatusBadRequest, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"status": string(models.NodeTurnStatusOK)})
}
