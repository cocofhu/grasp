package routes

import (
	"net/http"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"

	apperr "github.com/cocofhu/grasp/kernel/errors"
	sandboxcodes "github.com/cocofhu/grasp/plugins/sandbox/api/errcodes"
	"github.com/cocofhu/grasp/plugins/sandbox/gateway"
	sandboxapi "github.com/cocofhu/grasp/plugins/sandbox/records/api"
)

// desktopSandbox resolves the sandbox for the desktop routes. Conversation sandboxes
// are visible to their owner only.
func (h *handlers) desktopSandbox(c *gin.Context) (*sandboxapi.ConnectionRecord, bool) {
	if h.Sbx == nil {
		h.WriteError(c, apperr.New(http.StatusServiceUnavailable, sandboxcodes.SandboxServiceUnavailable, "sandbox service unavailable", nil))
		return nil, false
	}
	id, ok := h.ParseUintParam(c, "id")
	if !ok {
		h.WriteError(c, h.InvalidID)
		return nil, false
	}
	user, ok := h.User(c)
	if !ok {
		return nil, false
	}
	row, err := h.Sbx.ConnectionRecord(c.Request.Context(), id, user)
	if err != nil || row == nil {
		h.WriteError(c, apperr.New(http.StatusNotFound, sandboxcodes.SandboxNotFound, "sandbox not found", map[string]any{"sandbox": id}))
		return nil, false
	}
	if !row.Running {
		h.WriteError(c, apperr.New(http.StatusConflict, sandboxcodes.SandboxNotRunning, "sandbox not running", map[string]any{"status": row.Status}))
		return nil, false
	}
	return row, true
}

// SandboxDesktopStatus handles GET /api/sandboxes/:id/desktop.
func (h *handlers) SandboxDesktopStatus(c *gin.Context) {
	row, ok := h.desktopSandbox(c)
	if !ok {
		return
	}
	st, err := h.Sbx.DesktopStatus(c.Request.Context(), row.ID)
	if err != nil {
		h.WriteError(c, apperr.Wrap(err, http.StatusBadGateway, sandboxcodes.DesktopStatusUnavailable, "desktop status unavailable", nil))
		return
	}
	c.JSON(http.StatusOK, st)
}

// SandboxDesktopControl handles PUT /api/sandboxes/:id/desktop/control
// {holder: user|agent, client}. Only a signed-in session may change control;
// public share tickets never reach /api.
func (h *handlers) SandboxDesktopControl(c *gin.Context) {
	if !h.RequireSession(c) {
		return
	}
	var body struct {
		Holder desktopHolder `json:"holder"`
		Client string        `json:"client"`
	}
	if err := c.ShouldBindJSON(&body); err != nil {
		h.WriteError(c, h.InvalidBody)
		return
	}
	body.Holder = desktopHolder(strings.TrimSpace(string(body.Holder)))
	if body.Holder != desktopHolderUser && body.Holder != desktopHolderAgent {
		h.WriteError(c, apperr.New(http.StatusBadRequest, sandboxcodes.DesktopHolderInvalid, "holder must be user or agent", nil))
		return
	}
	row, ok := h.desktopSandbox(c)
	if !ok {
		return
	}
	client := h.Username(c) + ":" + strings.TrimSpace(body.Client)
	st, err := h.Sbx.SetDesktopControl(c.Request.Context(), row.ID, string(body.Holder), client)
	if err != nil {
		h.WriteError(c, apperr.Wrap(err, http.StatusBadGateway, sandboxcodes.DesktopControlUnavailable, "desktop control unavailable", nil))
		return
	}
	h.Sbx.TouchActivity(row.ID)
	c.JSON(http.StatusOK, st)
}

// SandboxDesktopClipboard shares the VNC clipboard transport. Browsers can
// submit text and read ownership metadata without a generic Runtime proxy.
func (h *handlers) SandboxDesktopClipboard(c *gin.Context) {
	if !h.RequireSession(c) {
		return
	}
	row, ok := h.desktopSandbox(c)
	if !ok {
		return
	}
	if !h.Sbx.CanWriteClipboard(c.Request.Context(), row, h.Username(c)) {
		h.WriteError(c, apperr.New(http.StatusNotFound, sandboxcodes.SandboxNotFound, "sandbox not found", map[string]any{"sandbox": row.ID}))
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
			h.WriteError(c, h.InvalidBody)
			return
		}
		state, err = h.Sbx.SetDesktopClipboard(ctx, row.ID, &session, body.Text)
	} else {
		var after gateway.DesktopClipboardState
		if token := c.Query("after"); token != "" {
			generation, revision, _ := strings.Cut(token, ":")
			n, parseErr := strconv.ParseUint(revision, 10, 64)
			if parseErr != nil || generation == "" {
				h.WriteError(c, h.InvalidBody)
				return
			}
			after.Generation, after.Revision = generation, n
		}
		state, err = h.Sbx.DesktopClipboardState(ctx, row.ID, &session, after)
	}
	if err != nil {
		h.WriteError(c, apperr.Wrap(err, http.StatusBadGateway, sandboxcodes.DesktopStatusUnavailable, "desktop clipboard unavailable", nil))
		return
	}
	h.Sbx.TouchActivity(row.ID)
	c.JSON(http.StatusOK, state)
}
