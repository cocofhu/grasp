package handlers

import (
	"net/http"

	"github.com/gin-gonic/gin"

	"github.com/cocofhu/grasp/internal/soloflow/session"
)

func (h *Handlers) ListProposals(c *gin.Context) {
	user, ok := h.sessionUser(c)
	if !ok {
		return
	}
	rows, err := h.Solo.ListProposals(c.Request.Context(), user, c.Param("id"))
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, rows)
}

func (h *Handlers) CreateProposal(c *gin.Context) {
	user, ok := h.sessionUser(c)
	if !ok {
		return
	}
	var input session.ProposalInput
	if c.ShouldBindJSON(&input) != nil {
		writeError(c, errInvalidRequestBody)
		return
	}
	row, err := h.Solo.Propose(c.Request.Context(), user, c.Param("id"), input)
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, row)
}

func (h *Handlers) ConfirmProposal(c *gin.Context) {
	user, ok := h.sessionUser(c)
	if !ok {
		return
	}
	var edits session.ProposalEdits
	if c.ShouldBindJSON(&edits) != nil {
		writeError(c, errInvalidRequestBody)
		return
	}
	row, err := h.Solo.ConfirmProposal(c.Request.Context(), user, c.Param("id"), c.Param("proposalId"), edits)
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, row)
}

func (h *Handlers) CancelProposal(c *gin.Context) {
	user, ok := h.sessionUser(c)
	if !ok {
		return
	}
	row, err := h.Solo.CancelProposal(c.Request.Context(), user, c.Param("id"), c.Param("proposalId"))
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, row)
}
