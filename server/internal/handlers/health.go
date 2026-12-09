package handlers

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/cocofhu/grasp/internal/apperr"
	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/reporting"
	"github.com/cocofhu/grasp/internal/version"
	"github.com/gin-gonic/gin"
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

// MCPRPC is the run-scoped grasp-tool MCP endpoint. The in-container
// Cursor agent connects here (URL + Bearer token injected at ACP
// session/new) and calls write_artifact / read_artifact / list_artifacts.
// Streamable-HTTP: POST carries JSON-RPC, GET streams server notifications,
// and DELETE terminates only the identified MCP session.
func (h *Handlers) MCPRPC(c *gin.Context) {
	runID := c.Param("runId")
	token := bearer(c.GetHeader("Authorization"))
	if h.MCP == nil {
		writeError(c, apperr.New(http.StatusUnauthorized, apperr.AuthenticationRequired, "unauthorized", nil))
		return
	}
	h.MCP.ServeRunHTTP(c.Writer, c.Request, runID, token)
}

func bearer(h string) string {
	if strings.HasPrefix(strings.ToLower(h), "bearer ") {
		return strings.TrimSpace(h[7:])
	}
	return strings.TrimSpace(h)
}

type serverProbeResponse struct {
	Status                models.ServerProbeStatus `json:"status"`
	Ready                 *bool                    `json:"ready,omitempty"`
	VNCPreview            *bool                    `json:"vnc_preview,omitempty"`
	Commit                string                   `json:"commit,omitempty"`
	Message               string                   `json:"message,omitempty"`
	GraceRemainingSeconds *int                     `json:"grace_remaining_seconds,omitempty"`
}

// Health is the readiness probe. During shutdown it returns 503 with grace info;
// an unreadable database also returns 503 so the pod is taken out of service.
func (h *Handlers) Health(c *gin.Context) {
	ready := false
	response := serverProbeResponse{Ready: &ready}
	if h.Shutdown != nil && h.Shutdown.IsDraining() {
		grace := h.Shutdown.GraceRemainingSeconds()
		response.Status = models.ServerProbeStatusShuttingDown
		response.Message = "server is shutting down and not accepting new requests"
		response.GraceRemainingSeconds = &grace
		c.JSON(http.StatusServiceUnavailable, response)
		return
	}
	if h.Runs != nil {
		ctx, cancel := context.WithTimeout(c.Request.Context(), 2*time.Second)
		err := h.Runs.Ping(ctx)
		cancel()
		if err != nil {
			_ = c.Error(err)
			response.Status = models.ServerProbeStatusDatabaseError
			response.Message = "database unavailable: " + err.Error()
			c.JSON(http.StatusServiceUnavailable, response)
			return
		}
	}
	ready = true
	vncPreview := h.Browser != nil
	response.Status = models.ServerProbeStatusReady
	response.VNCPreview = &vncPreview
	response.Commit = version.ShortSHA()
	c.JSON(http.StatusOK, response)
}

// Live is the liveness probe: always 200 while the process is up.
func (h *Handlers) Live(c *gin.Context) {
	c.JSON(http.StatusOK, serverProbeResponse{Status: models.ServerProbeStatusAlive})
}

// PlatformStatus returns the shell StatusMetrics (Auth-protected via /api group).
// Query: timezone=IANA (preferred), utcOffsetMinutes=int (fallback, east of UTC positive).
func (h *Handlers) PlatformStatus(c *gin.Context) {
	if h.Dash == nil {
		writeError(c, apperr.New(http.StatusInternalServerError, apperr.DashboardUnavailable, "dashboard unavailable", nil))
		return
	}
	q := reporting.PlatformStatusQuery{
		Timezone: c.Query("timezone"),
	}
	if raw := strings.TrimSpace(c.Query("utcOffsetMinutes")); raw != "" {
		mins, err := strconv.Atoi(raw)
		if err != nil {
			writeError(c, apperr.New(http.StatusBadRequest, apperr.UTCOffsetInvalid, "invalid utcOffsetMinutes", nil))
			return
		}
		q.UTCOffsetMinutes = &mins
	}
	st, err := h.Dash.PlatformStatus(c.Request.Context(), q)
	if err != nil {
		if errors.Is(err, reporting.ErrInvalidTokenStatsTimezone) {
			writeErrorStatus(c, http.StatusBadRequest, err)
			return
		}
		writeError(c, err)
		return
	}
	st.RunningCount += h.workingWaitingRunCount()
	c.JSON(http.StatusOK, st)
}

// workingWaitingRunCount counts waiting_human runs whose current node is not
// actually waiting: a manual session with a turn running (busy), or a
// successor visit that already started before the run status caught up. The
// board and sidebar list these as executing, so the status bar counts them too.
func (h *Handlers) workingWaitingRunCount() int64 {
	if h.Runs == nil {
		return 0
	}
	var n int64
	for _, cn := range h.runCurrentNodes(h.Runs.List([]models.RunStatus{models.RunStatusWaitingHuman}, "")) {
		if cn.State != models.NodeStateWaitingHuman {
			n++
		}
	}
	return n
}
