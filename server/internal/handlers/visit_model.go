package handlers

import (
	"net/http"
	"strconv"

	agentapi "github.com/cocofhu/grasp/internal/agentcatalog/api"

	"github.com/cocofhu/grasp/internal/apperr"
	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/services"

	"github.com/gin-gonic/gin"
)

type visitModelBody struct {
	Iteration       int     `json:"iteration"`
	ConfigurationID *string `json:"configurationId"`
	ModelID         *string `json:"modelId"`
	ReasoningEffort *string `json:"reasoningEffort"`
	ServiceTier     *string `json:"serviceTier"`
}

// GetVisitModel handles GET /api/runs/:id/nodes/:nodeId/model?iteration=.
func (h *Handlers) GetVisitModel(c *gin.Context) {
	iteration, _ := strconv.Atoi(c.Query("iteration"))
	choice, err := services.GetVisitModel(h.Runs.DB(), c.Param("id"), c.Param("nodeId"), iteration)
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, choice)
}

// SetVisitModel handles POST /api/runs/:id/nodes/:nodeId/model.
// It records the choice for this visit only. The sandbox is aligned when the
// next chat turn starts, so a turn that is already generating keeps its model.
func (h *Handlers) SetVisitModel(c *gin.Context) {
	if h.Agents == nil || h.Runs == nil {
		writeError(c, apperr.New(http.StatusServiceUnavailable, apperr.ModelChoiceUnavailable, "model choice unavailable", nil))
		return
	}
	var body visitModelBody
	if err := c.ShouldBindJSON(&body); err != nil {
		writeError(c, errInvalidRequestBody)
		return
	}
	runID, nodeID := c.Param("id"), c.Param("nodeId")
	run, ok := h.Runs.Get(runID)
	if !ok {
		writeError(c, errRunNotFound)
		return
	}
	node := run.Graph.FindNode(nodeID)
	if node == nil {
		writeError(c, errNodeNotFound)
		return
	}
	agent, found := h.previewModelAgent(models.AgentProfile(node.Config))
	if !found {
		writeError(c, apperr.New(http.StatusBadRequest, apperr.AgentNotFound, "agent not found", map[string]any{"agent": models.AgentProfile(node.Config)}))
		return
	}
	choice, err := services.SetVisitModel(h.Runs.DB(), agent, runID, nodeID, body.Iteration, body.ConfigurationID, body.ModelID, body.ReasoningEffort, body.ServiceTier)
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, choice)
}

func (h *Handlers) visitModelAgent(runID, nodeID string) (agentapi.Agent, bool) {
	if h.Agents == nil || h.Runs == nil {
		return agentapi.Agent{}, false
	}
	run, ok := h.Runs.Get(runID)
	if !ok {
		return agentapi.Agent{}, false
	}
	node := run.Graph.FindNode(nodeID)
	if node == nil {
		return agentapi.Agent{}, false
	}
	return h.previewModelAgent(models.AgentProfile(node.Config))
}
