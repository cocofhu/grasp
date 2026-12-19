package handlers

import (
	"errors"
	"net/http"

	"github.com/gin-gonic/gin"

	"github.com/cocofhu/grasp/internal/agentcatalog/api/profile"
	"github.com/cocofhu/grasp/internal/apperr"
	onboardingapi "github.com/cocofhu/grasp/internal/onboarding/api"
)

var errTeamUnavailable = apperr.New(http.StatusServiceUnavailable, apperr.TeamUnavailable, "team service unavailable", nil)

// BootstrapAgentTeam handles POST /api/agent-teams/bootstrap.
func (h *Handlers) BootstrapAgentTeam(c *gin.Context) {
	if h.Team == nil {
		writeError(c, errTeamUnavailable)
		return
	}
	var req onboardingapi.TeamBootstrapRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		writeError(c, errInvalidRequestBody)
		return
	}
	sess, err := h.Team.Bootstrap(req)
	if err != nil {
		status := http.StatusBadRequest
		switch {
		case errors.Is(err, onboardingapi.ErrTeamAgentConflict):
			status = http.StatusConflict
		case errors.Is(err, onboardingapi.ErrTeamValidation), errors.Is(err, profile.ErrInvalidAgentName),
			errors.Is(err, profile.ErrInvalidAcpBackend):
			status = http.StatusBadRequest
		default:
			status = http.StatusInternalServerError
		}
		writeErrorStatus(c, status, err)
		return
	}
	c.JSON(http.StatusAccepted, sess)
}

// GetAgentTeamBootstrap handles GET /api/agent-teams/bootstrap/:id.
func (h *Handlers) GetAgentTeamBootstrap(c *gin.Context) {
	if h.Team == nil {
		writeError(c, errTeamUnavailable)
		return
	}
	sess, err := h.Team.GetSession(c.Param("id"))
	if err != nil {
		if errors.Is(err, onboardingapi.ErrTeamSessionNotFound) {
			writeErrorStatus(c, http.StatusNotFound, err)
			return
		}
		writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, sess)
}

// RetryAgentTeamBootstrap handles POST /api/agent-teams/bootstrap/:id/retry.
func (h *Handlers) RetryAgentTeamBootstrap(c *gin.Context) {
	if h.Team == nil {
		writeError(c, errTeamUnavailable)
		return
	}
	sess, err := h.Team.Retry(c.Param("id"))
	if err != nil {
		status := http.StatusBadRequest
		if errors.Is(err, onboardingapi.ErrTeamSessionNotFound) {
			status = http.StatusNotFound
		}
		writeErrorStatus(c, status, err)
		return
	}
	c.JSON(http.StatusAccepted, sess)
}

// ListAgentTeamTemplates handles GET /api/agent-teams/templates.
// Includes conversation extras (preflight).
func (h *Handlers) ListAgentTeamTemplates(c *gin.Context) {
	if h.Team == nil {
		c.JSON(http.StatusOK, gin.H{"items": h.Agents.Builtins().AllCreateTemplates()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"items": h.Team.ListTemplates()})
}
