package handlers

import (
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"

	"github.com/cocofhu/grasp/internal/agentcatalog/api/profile"
	"github.com/cocofhu/grasp/internal/apperr"
	sandboxapi "github.com/cocofhu/grasp/internal/sandbox/api"
)

// ListMCPPresets handles GET /api/mcp-presets: the built-in MCP templates the
// MCP tab offers as quick-add entries.
func (h *Handlers) ListMCPPresets(c *gin.Context) {
	c.JSON(http.StatusOK, gin.H{"presets": profile.MCPPresets()})
}

func (h *Handlers) canWriteSandboxClipboard(row *sandboxapi.ConnectionRecord, username string) bool {
	if row == nil || username == "" || row.ProjectOwner != username {
		return false
	}
	current, err := h.Sbx.ConnectionRecord(row.ID)
	return err == nil && current != nil && current.ProjectOwner == username && current.Name == row.Name && current.Running
}

// desktopSandbox resolves the sandbox for the desktop routes. Conversation sandboxes
// are visible to their owner only.
func (h *Handlers) desktopSandbox(c *gin.Context) (*sandboxapi.ConnectionRecord, bool) {
	if h.Sbx == nil {
		writeError(c, apperr.New(http.StatusServiceUnavailable, apperr.SandboxServiceUnavailable, "sandbox service unavailable", nil))
		return nil, false
	}
	id, ok := parseUintParam(c, "id")
	if !ok {
		writeError(c, errSandboxIDInvalid)
		return nil, false
	}
	row, err := h.Sbx.ConnectionRecord(id)
	if err != nil || row == nil {
		writeError(c, apperr.New(http.StatusNotFound, apperr.SandboxNotFound, "sandbox not found", map[string]any{"sandbox": id}))
		return nil, false
	}
	if user := sessionUsername(c); row.ProjectOwner == "" || row.ProjectOwner != user {
		writeError(c, apperr.New(http.StatusNotFound, apperr.SandboxNotFound, "sandbox not found", map[string]any{"sandbox": id}))
		return nil, false
	}
	if !row.Running {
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
