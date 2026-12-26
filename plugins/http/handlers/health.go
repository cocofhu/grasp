package handlers

import (
	"context"
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	apperr "github.com/cocofhu/grasp/kernel/errors"
	"github.com/cocofhu/grasp/plugins/http/internal/version"
)

// SandboxInject serves a short-lived ConfigHome .tgz for gateway
// config.bundleUrl / SANDBOX_INJECT. Auth is the one-shot Bearer from Create
// (not session cookie). Must stay outside /api auth middleware.
func (h *Handlers) SandboxInject(c *gin.Context) {
	if h.InjectBundles == nil {
		writeError(c, apperr.New(http.StatusServiceUnavailable, apperr.APIServiceUnavailable, "inject store unavailable", nil))
		return
	}
	h.InjectBundles.ServeHTTP(c.Writer, c.Request, c.Param("id"))
}

// MCPRPC is the session-scoped grasp-tool MCP endpoint. The in-container
// Cursor agent connects here (URL + Bearer token injected at ACP
// session/new) and calls write_artifact / read_artifact / list_artifacts.
// Streamable-HTTP: POST carries JSON-RPC, GET streams server notifications,
// and DELETE terminates only the identified MCP session.
func (h *Handlers) MCPRPC(c *gin.Context) {
	sessionID := c.Param("sessionId")
	token := h.BearerToken(c)
	if h.MCP == nil {
		writeError(c, apperr.New(http.StatusUnauthorized, apperr.AuthenticationRequired, "unauthorized", nil))
		return
	}
	h.MCP.ServeSessionHTTP(c.Writer, c.Request, sessionID, token)
}

// BearerToken extracts the session credential for scoped routes.
func (*Handlers) BearerToken(c *gin.Context) string { return bearer(c.GetHeader("Authorization")) }

func bearer(h string) string {
	if strings.HasPrefix(strings.ToLower(h), "bearer ") {
		return strings.TrimSpace(h[7:])
	}
	return strings.TrimSpace(h)
}

type serverProbeResponse struct {
	Status                ServerProbeStatus `json:"status"`
	Ready                 *bool             `json:"ready,omitempty"`
	VNCPreview            *bool             `json:"vnc_preview,omitempty"`
	Commit                string            `json:"commit,omitempty"`
	Message               string            `json:"message,omitempty"`
	GraceRemainingSeconds *int              `json:"grace_remaining_seconds,omitempty"`
}

// Health is the readiness probe. During shutdown it returns 503 with grace info;
// an unreadable database also returns 503 so the pod is taken out of service.
func (h *Handlers) Health(c *gin.Context) {
	ready := false
	response := serverProbeResponse{Ready: &ready}
	if h.Shutdown != nil && h.Shutdown.IsDraining() {
		grace := h.Shutdown.GraceRemainingSeconds()
		response.Status = ServerProbeStatusShuttingDown
		response.Message = "server is shutting down and not accepting new requests"
		response.GraceRemainingSeconds = &grace
		c.JSON(http.StatusServiceUnavailable, response)
		return
	}
	if h.Ping != nil {
		ctx, cancel := context.WithTimeout(c.Request.Context(), 2*time.Second)
		err := h.Ping(ctx)
		cancel()
		if err != nil {
			_ = c.Error(err)
			response.Status = ServerProbeStatusDatabaseError
			response.Message = "database unavailable: " + err.Error()
			c.JSON(http.StatusServiceUnavailable, response)
			return
		}
	}
	ready = true
	vncPreview := h.VNCPreview != nil && h.VNCPreview()
	response.Status = ServerProbeStatusReady
	response.VNCPreview = &vncPreview
	response.Commit = version.Normalize(h.BuildRevision)
	c.JSON(http.StatusOK, response)
}

// Live is the liveness probe: always 200 while the process is up.
func (h *Handlers) Live(c *gin.Context) {
	c.JSON(http.StatusOK, serverProbeResponse{Status: ServerProbeStatusAlive})
}
