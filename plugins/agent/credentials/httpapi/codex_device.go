package httpapi

import (
	"errors"
	"net/http"

	"github.com/gin-gonic/gin"

	apperr "github.com/cocofhu/grasp/kernel/errors"
	agentcodes "github.com/cocofhu/grasp/plugins/agent/api/errcodes"
	"github.com/cocofhu/grasp/plugins/agent/credentials/api/codexoauth"
	deviceapi "github.com/cocofhu/grasp/plugins/agent/credentials/api/device"
	auditapi "github.com/cocofhu/grasp/plugins/identity/audit/api"
)

var errCodexDeviceUnavailable = errors.New("Codex sign-in is not available")

func (h *deviceHandlers) codexFlow(c *gin.Context) deviceapi.CodexDeviceFlow {
	svc := h.codex
	if svc == nil {
		h.WriteError(c, apperr.Wrap(errCodexDeviceUnavailable, http.StatusNotFound, agentcodes.CodexDeviceLoginDisabled, errCodexDeviceUnavailable.Error(), nil))
	}
	return svc
}

// codexDeviceStatus reports whether "Sign in to ChatGPT with a device code" is available.
// GET /api/installation/credentials/codex/device
func (h *deviceHandlers) codexDeviceStatus(c *gin.Context) {
	c.JSON(http.StatusOK, gin.H{"enabled": h.codex != nil})
}

// startCodexDevice requests a user code. The device auth ID never leaves the server.
// POST /api/installation/credentials/codex/device
func (h *deviceHandlers) startCodexDevice(c *gin.Context) {
	svc := h.codexFlow(c)
	if svc == nil {
		return
	}
	var b deviceStartBody
	if err := c.ShouldBindJSON(&b); err != nil {
		h.WriteError(c, h.InvalidBody)
		return
	}
	out, err := svc.Start(c.Request.Context(), h.Owner(c), b.Name, b.CredentialID)
	if err != nil {
		h.writeCodexDeviceErr(c, err)
		return
	}
	c.JSON(http.StatusOK, out)
}

// pollCodexDevice checks the sign-in once and saves the login on success.
// POST /api/installation/credentials/codex/device/:sessionId/poll
func (h *deviceHandlers) pollCodexDevice(c *gin.Context) {
	svc := h.codexFlow(c)
	if svc == nil {
		return
	}
	out, err := svc.Poll(c.Request.Context(), h.Owner(c), c.Param("sessionId"))
	if err != nil {
		h.writeCodexDeviceErr(c, err)
		return
	}
	if out.Status == deviceapi.CodexDeviceSuccess && out.Credential != nil {
		v := out.Credential
		summary, verb := "create credential (codex device code)", "create"
		if out.Updated {
			summary, verb = "update credential (codex device code)", "update"
		}
		h.RecordAudit(c, auditapi.Record{
			Action:       auditapi.AuditActionInstallationConfig,
			ResourceType: "credential", ResourceID: v.ID, Outcome: string(auditapi.AuditOutcomeOK), Summary: summary,
			Payload: map[string]any{"type": v.Type, "provider": v.Provider, "name": v.Name, "toolId": v.ToolID, "authMethod": "device_code", "operation": verb},
		})
	}
	c.JSON(http.StatusOK, out)
}

// cancelCodexDevice drops a session; it is idempotent.
// DELETE /api/installation/credentials/codex/device/:sessionId
func (h *deviceHandlers) cancelCodexDevice(c *gin.Context) {
	svc := h.codexFlow(c)
	if svc == nil {
		return
	}
	if err := svc.Cancel(c.Request.Context(), h.Owner(c), c.Param("sessionId")); err != nil {
		h.WriteCredentialError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"status": deviceapi.CodexDeviceCancelled})
}

func (h *deviceHandlers) writeCodexDeviceErr(c *gin.Context, err error) {
	switch {
	case errors.Is(err, deviceapi.ErrCodexDeviceNotEnabled):
		h.WriteError(c, apperr.Wrap(err, http.StatusConflict, agentcodes.CodexDeviceNotEnabled, err.Error(), nil))
	case errors.Is(err, deviceapi.ErrCodexDeviceSessionNotFound):
		h.WriteError(c, apperr.Wrap(err, http.StatusNotFound, agentcodes.DeviceLoginSessionNotFound, err.Error(), nil))
	case errors.Is(err, deviceapi.ErrCodexDeviceTarget):
		h.WriteError(c, apperr.Wrap(err, http.StatusBadRequest, agentcodes.CodexDeviceInvalidTarget, err.Error(), nil))
	case isCodexAuthErr(err):
		h.WriteError(c, apperr.Wrap(err, http.StatusBadGateway, agentcodes.CodexSignInUpstreamFailed, "OpenAI sign-in service failed: "+err.Error(), nil))
	default:
		h.WriteCredentialError(c, err)
	}
}

func isCodexAuthErr(err error) bool {
	var oe *codexoauth.Error
	return errors.As(err, &oe) || errors.Is(err, codexoauth.ErrTransport)
}
