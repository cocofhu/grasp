package handlers

import (
	"context"
	"errors"
	"net/http"

	"github.com/gin-gonic/gin"

	"github.com/cocofhu/grasp/plugins/sandbox/gateway"
	sandboxapi "github.com/cocofhu/grasp/plugins/sandbox/records/api"
)

// SandboxVNC is the one VNC address of a sandbox: /sandbox-vnc/:sandboxId/ws.
// Console and session pages all watch the sandbox desktop through it; app
// ports are pages on that desktop, not addresses of their own.
func (h *Handlers) SandboxVNC(c *gin.Context) {
	row, ip := h.desktopViewerSandbox(c, true)
	if row == nil {
		return
	}
	h.Sbx.TouchActivity(row.ID)
	h.serveDesktopVNC(c, row.Name, ip, h.desktopClipboardOptions(c.Request.Context(), row, sessionUsername(c)))
}

func (h *Handlers) desktopClipboardOptions(ctx context.Context, row *sandboxapi.ConnectionRecord, username string) desktopVNCOptions {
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
func (h *Handlers) SandboxAudio(c *gin.Context) {
	row, ip := h.desktopViewerSandbox(c, false)
	if row == nil {
		return
	}
	upstreamURL, err := h.Browser.AudioWebSocketURL(c.Request.Context(), row.Name, ip)
	if err != nil {
		c.String(http.StatusBadGateway, "desktop audio unavailable")
		return
	}
	serveDesktopAudio(c, upstreamURL)
}

// desktopViewerSandbox authorizes the viewer and resolves the sandbox desktop host,
// recovering a stopped sandbox when wake is set. On failure it has already
// written the response.
func (h *Handlers) desktopViewerSandbox(c *gin.Context, wake bool) (*sandboxapi.ConnectionRecord, string) {
	if h.Auth != nil {
		if _, ok := h.Auth.RequireSession(c); !ok {
			return nil, ""
		}
	}
	if h.Browser == nil {
		c.String(http.StatusServiceUnavailable, "vnc preview disabled")
		return nil, ""
	}
	if h.Sbx == nil {
		c.String(http.StatusServiceUnavailable, "sandbox service unavailable")
		return nil, ""
	}
	id, ok := parseUintParam(c, "sandboxId")
	if !ok {
		c.String(http.StatusBadRequest, "bad sandbox id")
		return nil, ""
	}

	user, ok := h.sandboxUser(c)
	if !ok {
		return nil, ""
	}
	row, err := h.Sbx.ConnectionRecord(c.Request.Context(), id, user)
	if err != nil || row == nil || row.Name == "" {
		c.String(http.StatusNotFound, "sandbox not found")
		return nil, ""
	}
	if !row.Running && wake {
		if _, _, err := h.Sbx.EnsureRunning(c.Request.Context(), id); err != nil {
			c.String(http.StatusConflict, "sandbox recovery unavailable: %v", err)
			return nil, ""
		}
	}
	sandboxIP, code, msg := h.resolveDesktopSandbox(c.Request.Context(), row.Name)
	if code != 0 {
		c.String(code, msg)
		return nil, ""
	}
	return row, sandboxIP
}
