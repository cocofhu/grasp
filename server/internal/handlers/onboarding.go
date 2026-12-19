package handlers

import (
	"errors"
	"net/http"

	"github.com/gin-gonic/gin"

	"github.com/cocofhu/grasp/internal/agentcatalog/api/profile"
	"github.com/cocofhu/grasp/internal/apperr"
	onboardingapi "github.com/cocofhu/grasp/internal/onboarding/api"
)

// BootstrapOnboarding handles POST /api/installation/bootstrap-onboarding.
// Validate model and template selections before provisioning any Agents.
func (h *Handlers) BootstrapOnboarding(c *gin.Context) {
	if h.Onboarding == nil {
		writeError(c, apperr.New(http.StatusInternalServerError, apperr.OnboardingUnavailable, "onboarding unavailable", nil))
		return
	}
	var req onboardingapi.OnboardingBootstrapRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		writeError(c, errInvalidRequestBody)
		return
	}
	result, err := h.Onboarding.Bootstrap(req)
	if err != nil {
		switch {
		case errors.Is(err, onboardingapi.ErrOnboardingModelRequired),
			errors.Is(err, profile.ErrInvalidAgentName),
			errors.Is(err, profile.ErrInvalidAcpBackend),
			errors.Is(err, onboardingapi.ErrOnboardingInvalidTeam):
			writeErrorStatus(c, http.StatusBadRequest, err)
		case isSecretsKeyErr(err):
			writeSecretsKeyErr(c, err)
		default:
			writeErrorStatus(c, http.StatusBadRequest, err)
		}
		return
	}
	c.JSON(http.StatusOK, result)
}
