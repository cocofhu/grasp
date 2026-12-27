package handlers

import (
	"net/http"

	"github.com/gin-gonic/gin"

	"github.com/cocofhu/grasp/plugins/conversation/records/api/turn"
)

func (h *Handlers) DecideConversationReview(c *gin.Context) {
	user, ok := h.conversationReady(c)
	if !ok {
		return
	}
	var body struct {
		TurnID string            `json:"turnId"`
		Choice turn.ReviewChoice `json:"choice"`
	}
	if err := c.ShouldBindJSON(&body); err != nil || !validClientMessageID(body.TurnID) || (body.Choice != turn.ReviewContinue && body.Choice != turn.ReviewCancel) {
		writeError(c, errInvalidRequestBody)
		return
	}
	applied, err := h.Conversation.DecideActionReview(c.Request.Context(), c.Param("id"), user, body.TurnID, body.Choice)
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"applied": applied})
}
