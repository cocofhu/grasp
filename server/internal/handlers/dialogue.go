package handlers

import (
	"net/http"

	"github.com/cocofhu/grasp/internal/apperr"
	"github.com/gin-gonic/gin"
)

// NodeDialogue returns a node's current full dialogue state, the same value
// the run WebSocket sends as type:"dialogue". Clients call it when a tail
// frame does not fit the state they hold.
func (h *Handlers) NodeDialogue(c *gin.Context) {
	runID, nodeID := c.Param("id"), c.Param("nodeId")
	if _, ok := h.Runs.Get(runID); !ok {
		writeError(c, errRunNotFound)
		return
	}
	st, ok := h.Eng.DialogueSnapshot(runID, nodeID)
	if !ok {
		writeError(c, apperr.New(http.StatusNotFound, apperr.DialogueNotFound, "The conversation for this node and visit was not found", nil))
		return
	}
	c.JSON(http.StatusOK, st)
}
