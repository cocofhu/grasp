package handlers

import (
	"net/http"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"

	apperr "github.com/cocofhu/grasp/kernel/errors"
	agentloopcodes "github.com/cocofhu/grasp/plugins/agent-loop/api/errcodes"
	"github.com/cocofhu/grasp/plugins/agent/catalog/api/profile"
	projectscodes "github.com/cocofhu/grasp/plugins/projects/api/errcodes"
	sandboxcodes "github.com/cocofhu/grasp/plugins/sandbox/api/errcodes"
	"github.com/cocofhu/grasp/plugins/sandbox/gateway"
	sandboxapi "github.com/cocofhu/grasp/plugins/sandbox/records/api"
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
		writeError(c, apperr.New(http.StatusServiceUnavailable, projectscodes.SandboxServiceUnavailable, "sandbox service unavailable", nil))
		return nil, false
	}
	id, ok := parseUintParam(c, "id")
	if !ok {
		writeError(c, errSandboxIDInvalid)
		return nil, false
	}
	row, err := h.Sbx.ConnectionRecord(id)
	if err != nil || row == nil {
		writeError(c, apperr.New(http.StatusNotFound, sandboxcodes.SandboxNotFound, "sandbox not found", map[string]any{"sandbox": id}))
		return nil, false
	}
	if user := sessionUsername(c); row.ProjectOwner == "" || row.ProjectOwner != user {
		writeError(c, apperr.New(http.StatusNotFound, sandboxcodes.SandboxNotFound, "sandbox not found", map[string]any{"sandbox": id}))
		return nil, false
	}
	if !row.Running {
		writeError(c, apperr.New(http.StatusConflict, sandboxcodes.SandboxNotRunning, "sandbox not running", map[string]any{"status": row.Status}))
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
		writeError(c, apperr.Wrap(err, http.StatusBadGateway, agentloopcodes.DesktopStatusUnavailable, "desktop status unavailable", nil))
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
		writeError(c, apperr.New(http.StatusBadRequest, agentloopcodes.DesktopHolderInvalid, "holder must be user or agent", nil))
		return
	}
	row, ok := h.desktopSandbox(c)
	if !ok {
		return
	}
	client := sessionUsername(c) + ":" + strings.TrimSpace(body.Client)
	st, err := h.Sbx.SetDesktopControl(c.Request.Context(), row.ID, string(body.Holder), client)
	if err != nil {
		writeError(c, apperr.Wrap(err, http.StatusBadGateway, agentloopcodes.DesktopControlUnavailable, "desktop control unavailable", nil))
		return
	}
	h.Sbx.TouchActivity(row.ID)
	c.JSON(http.StatusOK, st)
}

// SandboxDesktopClipboard shares the VNC clipboard transport. Browsers can
// submit text and read ownership metadata without a generic Runtime proxy.
func (h *Handlers) SandboxDesktopClipboard(c *gin.Context) {
	if h.Auth != nil {
		if _, ok := h.Auth.RequireSession(c); !ok {
			return
		}
	}
	row, ok := h.desktopSandbox(c)
	if !ok {
		return
	}
	if !h.canWriteSandboxClipboard(row, sessionUsername(c)) {
		writeError(c, apperr.New(http.StatusNotFound, sandboxcodes.SandboxNotFound, "sandbox not found", map[string]any{"sandbox": row.ID}))
		return
	}
	var session gateway.BridgeSession
	var state gateway.DesktopClipboardState
	var err error
	ctx := c.Request.Context()
	if c.Request.Method == http.MethodPut {
		const maxText = 128 << 10
		var body struct {
			Text string `json:"text"`
		}
		c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 6*maxText+1024)
		if c.ShouldBindJSON(&body) != nil || body.Text == "" || len(body.Text) > maxText {
			writeError(c, errInvalidRequestBody)
			return
		}
		state, err = h.Sbx.SetDesktopClipboard(ctx, row.ID, &session, body.Text)
	} else {
		var after gateway.DesktopClipboardState
		if token := c.Query("after"); token != "" {
			generation, revision, _ := strings.Cut(token, ":")
			n, parseErr := strconv.ParseUint(revision, 10, 64)
			if parseErr != nil || generation == "" {
				writeError(c, errInvalidRequestBody)
				return
			}
			after.Generation, after.Revision = generation, n
		}
		state, err = h.Sbx.DesktopClipboardState(ctx, row.ID, &session, after)
	}
	if err != nil {
		writeError(c, apperr.Wrap(err, http.StatusBadGateway, agentloopcodes.DesktopStatusUnavailable, "desktop clipboard unavailable", nil))
		return
	}
	h.Sbx.TouchActivity(row.ID)
	c.JSON(http.StatusOK, state)
}
