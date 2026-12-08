package handlers

import (
	"errors"
	"net/http"

	"github.com/cocofhu/grasp/internal/agentcatalog"

	"github.com/cocofhu/grasp/internal/apperr"
	auditapi "github.com/cocofhu/grasp/internal/audit/api"
	"github.com/cocofhu/grasp/internal/models"
	onboardingapi "github.com/cocofhu/grasp/internal/onboarding/api"

	"github.com/gin-gonic/gin"
)

// BootstrapOnboarding handles POST /api/workspace/bootstrap-onboarding.
// Binds saved models and Git authorizations to the built-in team and role-free Solo Agent, then publishes the default workflow.
// It never starts a Run. Missing modelConfigurationId or an invalid team → 400 with no partial
// resources created.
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
			errors.Is(err, agentcatalog.ErrInvalidAgentName),
			errors.Is(err, agentcatalog.ErrInvalidAcpBackend),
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

// CreateWorkflowFromBaseline handles POST /api/workflows/from-baseline.
func (h *Handlers) CreateWorkflowFromBaseline(c *gin.Context) {
	if h.Onboarding == nil {
		writeError(c, apperr.New(http.StatusInternalServerError, apperr.BaselineWorkflowUnavailable, "baseline workflow service unavailable", nil))
		return
	}
	var req onboardingapi.CreateBaselineWorkflowRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		writeError(c, errInvalidRequestBody)
		return
	}
	wf, err := h.Onboarding.CreateFromBaseline(req)
	if err != nil {
		writeErrorStatus(c, http.StatusBadRequest, err)
		return
	}
	h.recordAudit(auditapi.Record{
		Actor:        h.auditActorFromContext(c),
		Action:       models.AuditActionWorkflowCreate,
		ResourceType: "workflow",
		ResourceID:   wf.ID,
		Outcome:      string(models.AuditOutcomeOK),
		Summary:      "create workflow from embedded baseline",
		Payload: map[string]any{
			"name": wf.Name, "status": wf.Status, "version": wf.Version,
		},
	})
	c.JSON(http.StatusCreated, workflowDTO(wf))
}
