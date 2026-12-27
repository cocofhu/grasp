package routes

import (
	"context"
	"errors"
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/gorilla/websocket"

	"github.com/cocofhu/grasp/plugins/desktop-browser/browser"
	"github.com/cocofhu/grasp/plugins/sandbox/gateway"
	sandboxapi "github.com/cocofhu/grasp/plugins/sandbox/records/api"
)

// SandboxVNC is the one VNC address of a sandbox: /sandbox-vnc/:sandboxId/ws.
// Console and session pages all watch the sandbox desktop through it; app
// ports are pages on that desktop, not addresses of their own.
func (h *handlers) SandboxVNC(c *gin.Context) {
	row, user, desktop := h.desktopViewerSandbox(c)
	if row == nil {
		return
	}
	ip, code, msg := h.resolveDesktopSandbox(c.Request.Context(), row.Name)
	if code != 0 {
		c.String(code, msg)
		return
	}
	viewer := browser.Viewer{SandboxID: row.ID, Name: row.Name, User: user}
	h.serveDesktopVNC(c, desktop, viewer, ip, h.desktopClipboardOptions(c.Request.Context(), row, user))
}

func (h *handlers) desktopClipboardOptions(ctx context.Context, row *sandboxapi.ConnectionRecord, username string) desktopVNCOptions {
	if !h.Sbx.CanWriteClipboard(ctx, row, username) {
		return desktopVNCOptions{}
	}
	var session gateway.BridgeSession
	return desktopVNCOptions{
		setClipboard: func(ctx context.Context, text string) (gateway.DesktopClipboardState, error) {
			if !h.Sbx.CanWriteClipboard(ctx, row, username) {
				return gateway.DesktopClipboardState{}, errors.New("sandbox clipboard access denied")
			}
			return h.Sbx.SetDesktopClipboard(ctx, row.ID, &session, text)
		},
		clipboardState: func(ctx context.Context, after gateway.DesktopClipboardState) (gateway.DesktopClipboardState, error) {
			if !h.Sbx.CanWriteClipboard(ctx, row, username) {
				return gateway.DesktopClipboardState{}, errors.New("sandbox clipboard access denied")
			}
			return h.Sbx.DesktopClipboardState(ctx, row.ID, &session, after)
		},
	}
}

// SandboxAudio streams the sound of the same desktop:
// /sandbox-audio/:sandboxId/ws. A viewer opens it next to its VNC session, so
// it never wakes a stopped sandbox.
func (h *handlers) SandboxAudio(c *gin.Context) {
	row, user, desktop := h.desktopViewerSandbox(c)
	if row == nil {
		return
	}
	viewer := browser.Viewer{SandboxID: row.ID, Name: row.Name, User: user}
	serveDesktopAudio(c, func() (*websocket.Conn, error) {
		return desktop.OpenAudio(c.Request.Context(), c.Query("viewer"), viewer)
	})
}

// Both upgrades require a current project owner and a running resident.
// In particular a delayed reconnect has no authority to resume a guest.
func (h *handlers) desktopViewerSandbox(c *gin.Context) (*sandboxapi.ConnectionRecord, string, *browser.Service) {
	if !h.RequireSession(c) {
		return nil, "", nil
	}
	var desktop *browser.Service
	if h.Browser != nil {
		desktop = h.Browser()
	}
	if desktop == nil {
		c.String(http.StatusServiceUnavailable, "vnc preview disabled")
		return nil, "", nil
	}
	if h.Sbx == nil {
		c.String(http.StatusServiceUnavailable, "sandbox service unavailable")
		return nil, "", nil
	}
	id, ok := h.ParseUintParam(c, "sandboxId")
	if !ok {
		c.String(http.StatusBadRequest, "bad sandbox id")
		return nil, "", nil
	}

	user, ok := h.User(c)
	if !ok {
		return nil, "", nil
	}
	row, err := h.Sbx.ConnectionRecord(c.Request.Context(), id, user)
	if err != nil || row == nil || row.Name == "" {
		c.String(http.StatusNotFound, "sandbox not found")
		return nil, "", nil
	}
	if !row.Running {
		c.String(http.StatusGone, "sandbox stopped")
		return nil, "", nil
	}
	return row, user, desktop
}
