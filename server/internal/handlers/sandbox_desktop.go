package handlers

import (
	"net/http"
	"strings"

	"github.com/cocofhu/grasp/internal/agentcatalog"

	"github.com/cocofhu/grasp/internal/apperr"
	"github.com/cocofhu/grasp/internal/models"

	"github.com/gin-gonic/gin"
)

// ListMCPPresets handles GET /api/mcp-presets: the built-in MCP templates the
// MCP tab offers as quick-add entries.
func (h *Handlers) ListMCPPresets(c *gin.Context) {
	c.JSON(http.StatusOK, gin.H{"presets": agentcatalog.MCPPresets()})
}

func (h *Handlers) canWriteSandboxClipboard(row *models.Sandbox, username string) bool {
	if row.Purpose != models.SandboxPurposeSolo {
		return true
	}
	if h.Solo == nil || row.ThreadID == "" {
		return false
	}
	_, err := h.Solo.Require(row.ThreadID, username)
	return err == nil
}

// desktopSandbox resolves the sandbox for the desktop routes. Solo sandboxes
// are visible to their owner only.
func (h *Handlers) desktopSandbox(c *gin.Context) (*models.Sandbox, bool) {
	if h.Sbx == nil {
		writeError(c, apperr.New(http.StatusServiceUnavailable, apperr.SandboxServiceUnavailable, "sandbox service unavailable", nil))
		return nil, false
	}
	id, ok := parseUintParam(c, "id")
	if !ok {
		writeError(c, errSandboxIDInvalid)
		return nil, false
	}
	row, err := h.Sbx.Get(id)
	if err != nil || row == nil {
		writeError(c, apperr.New(http.StatusNotFound, apperr.SandboxNotFound, "sandbox not found", map[string]any{"sandbox": id}))
		return nil, false
	}
	if row.Purpose == models.SandboxPurposeSolo && row.ThreadID != "" && h.Solo != nil {
		if _, err := h.Solo.Require(row.ThreadID, sessionUsername(c)); err != nil {
			writeError(c, apperr.New(http.StatusNotFound, apperr.SandboxNotFound, "sandbox not found", map[string]any{"sandbox": id}))
			return nil, false
		}
	}
	if row.Status != models.SandboxStatusRunning {
		writeError(c, apperr.New(http.StatusConflict, apperr.SandboxNotRunning, "sandbox not running", map[string]any{"status": row.Status}))
		return nil, false
	}
	return row, true
}

// SandboxDesktopStatus handles GET /api/sandboxes/:id/desktop.
func (h *Handlers) SandboxDesktopStatus(c *gin.Context) {
	row, ok := h.desktopSandbox(c)
	if !ok {
		return
	}
	st, err := h.Sbx.DesktopStatus(c.Request.Context(), row.ID)
	if err != nil {
		writeError(c, apperr.Wrap(err, http.StatusBadGateway, apperr.DesktopStatusUnavailable, "desktop status unavailable", nil))
		return
	}
	c.JSON(http.StatusOK, st)
}

// SandboxDesktopControl handles PUT /api/sandboxes/:id/desktop/control
// {holder: user|agent, client}. Only a signed-in session may change control;
// public share tickets never reach /api.
func (h *Handlers) SandboxDesktopControl(c *gin.Context) {
	if h.Auth != nil {
		if _, ok := h.Auth.RequireSession(c); !ok {
			return
		}
	}
	var body struct {
		Holder desktopHolder `json:"holder"`
		Client string        `json:"client"`
	}
	if err := c.ShouldBindJSON(&body); err != nil {
		writeError(c, errInvalidRequestBody)
		return
	}
	body.Holder = desktopHolder(strings.TrimSpace(string(body.Holder)))
	if body.Holder != desktopHolderUser && body.Holder != desktopHolderAgent {
		writeError(c, apperr.New(http.StatusBadRequest, apperr.DesktopHolderInvalid, "holder must be user or agent", nil))
		return
	}
	row, ok := h.desktopSandbox(c)
	if !ok {
		return
	}
	client := sessionUsername(c) + ":" + strings.TrimSpace(body.Client)
	st, err := h.Sbx.SetDesktopControl(c.Request.Context(), row.ID, string(body.Holder), client)
	if err != nil {
		writeError(c, apperr.Wrap(err, http.StatusBadGateway, apperr.DesktopControlUnavailable, "desktop control unavailable", nil))
		return
	}
	h.Sbx.TouchActivity(row.ID)
	c.JSON(http.StatusOK, st)
}
