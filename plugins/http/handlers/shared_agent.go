package handlers

import (
	"errors"
	"net/http"

	"github.com/gin-gonic/gin"

	apperr "github.com/cocofhu/grasp/kernel/errors"
	agentcodes "github.com/cocofhu/grasp/plugins/agent/api/errcodes"
	agentapi "github.com/cocofhu/grasp/plugins/agent/catalog/api"
	"github.com/cocofhu/grasp/plugins/agent/catalog/api/profile"
)

func sharedAgentDTO(cfg agentapi.SharedAgentConfig) gin.H {
	env := cfg.Env
	if env == nil {
		env = map[string]string{}
	}
	files := cfg.Files
	if files == nil {
		files = []agentapi.AgentFile{}
	}
	mcp := cfg.MCP
	if mcp == nil {
		mcp = []agentapi.MCPServer{}
	}
	return gin.H{
		"files":  files,
		"mcp":    mcp,
		"env":    env,
		"layout": cfg.Layout,
	}
}

// GetSharedAgent returns the shared Agent baseline (empty OK).
func (h *Handlers) GetSharedAgent(c *gin.Context) {
	if h.SharedAgent == nil {
		writeError(c, apperr.New(http.StatusNotFound, agentcodes.SharedAgentUnavailable, "Shared Agent settings are unavailable", nil))
		return
	}
	cfg, err := h.SharedAgent.Load()
	if err != nil {
		writeError(c, apperr.Wrap(err, http.StatusServiceUnavailable, apperr.APIServiceUnavailable, "could not read the shared agent settings", nil))
		return
	}
	c.JSON(http.StatusOK, sharedAgentDTO(cfg))
}

// PutSharedAgent replaces the shared Agent baseline.
func (h *Handlers) PutSharedAgent(c *gin.Context) {
	if h.SharedAgent == nil {
		writeError(c, apperr.New(http.StatusInternalServerError, agentcodes.SharedAgentUnavailable, "shared agent unavailable", nil))
		return
	}
	var cfg agentapi.SharedAgentConfig
	if err := c.ShouldBindJSON(&cfg); err != nil {
		writeError(c, errInvalidRequestBody)
		return
	}
	if cfg.Env == nil {
		cfg.Env = map[string]string{}
	}
	if err := h.SharedAgent.Save(cfg); err != nil {
		status := http.StatusInternalServerError
		if errors.Is(err, profile.ErrInvalidAcpBackend) || errors.Is(err, profile.ErrInvalidAgent) {
			status = http.StatusBadRequest
		}
		writeErrorStatus(c, status, err)
		return
	}
	h.GetSharedAgent(c)
}
