package handlers

import (
	"net/http"

	"github.com/gin-gonic/gin"

	"github.com/cocofhu/grasp/internal/apperr"
	onboardingapi "github.com/cocofhu/grasp/plugins/agent/onboarding/api"
)

// BootstrapOnboarding handles POST /api/installation/bootstrap-onboarding.
// Validate the selected model before provisioning the default Assistant.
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
		if isSecretsKeyErr(err) {
			writeSecretsKeyErr(c, err)
		} else {
			writeErrorStatus(c, http.StatusBadRequest, err)
		}
		return
	}
	c.JSON(http.StatusOK, result)
}
