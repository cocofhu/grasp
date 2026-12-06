package handlers

import (
	"errors"
	"net/http"

	"github.com/cocofhu/grasp/internal/apperr"
	"github.com/cocofhu/grasp/internal/modelrouting"
	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/services"

	"github.com/gin-gonic/gin"
)

type sharedAgentBody struct {
	AcpBackend   string                `json:"acpBackend"`
	ModelBinding *modelrouting.Binding `json:"modelBinding"`
	Files        []services.AgentFile  `json:"files"`
	MCP          []services.MCPServer  `json:"mcp"`
	Env          map[string]string     `json:"env"`
	Layout       services.AgentLayout  `json:"layout"`
}

func sharedAgentDTO(cfg services.SharedAgentConfig) gin.H {
	env := cfg.Env
	if env == nil {
		env = map[string]string{}
	}
	files := cfg.Files
	if files == nil {
		files = []services.AgentFile{}
	}
	mcp := cfg.MCP
	if mcp == nil {
		mcp = []services.MCPServer{}
	}
	dto := gin.H{
		"acpBackend": cfg.AcpBackend, "modelBinding": cfg.ModelBinding,
		"files":  files,
		"mcp":    mcp,
		"env":    env,
		"layout": cfg.Layout,
	}
	return dto
}

// GetSharedAgent returns the shared Agent baseline (empty OK).
func (h *Handlers) GetSharedAgent(c *gin.Context) {
	if h.SharedAgent == nil {
		writeError(c, apperr.New(http.StatusNotFound, apperr.SharedAgentUnavailable, "Shared Agent settings are unavailable", nil))
		return
	}
	c.JSON(http.StatusOK, sharedAgentDTO(h.SharedAgent.Get()))
}

// PutSharedAgent replaces the shared Agent baseline.
func (h *Handlers) PutSharedAgent(c *gin.Context) {
	if h.SharedAgent == nil {
		writeError(c, apperr.New(http.StatusInternalServerError, apperr.SharedAgentUnavailable, "shared agent unavailable", nil))
		return
	}
	var b sharedAgentBody
	if err := c.ShouldBindJSON(&b); err != nil {
		writeError(c, errInvalidRequestBody)
		return
	}
	cfg := services.SharedAgentConfig{
		AcpBackend: models.AcpBackend(b.AcpBackend), ModelBinding: b.ModelBinding,
		Files:  b.Files,
		MCP:    b.MCP,
		Env:    b.Env,
		Layout: b.Layout,
	}
	if cfg.Env == nil {
		cfg.Env = map[string]string{}
	}
	if err := h.SharedAgent.Save(cfg); err != nil {
		status := http.StatusInternalServerError
		if errors.Is(err, services.ErrInvalidAcpBackend) || errors.Is(err, services.ErrInvalidAgent) {
			status = http.StatusBadRequest
		}
		writeErrorStatus(c, status, err)
		return
	}
	c.JSON(http.StatusOK, sharedAgentDTO(h.SharedAgent.Get()))
}
