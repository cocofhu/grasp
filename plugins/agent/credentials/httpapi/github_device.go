package httpapi

import (
	"errors"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"

	apperr "github.com/cocofhu/grasp/kernel/errors"
	agentcodes "github.com/cocofhu/grasp/plugins/agent/api/errcodes"
	deviceapi "github.com/cocofhu/grasp/plugins/agent/credentials/api/device"
	auditapi "github.com/cocofhu/grasp/plugins/identity/audit/api"
)

type deviceStartBody struct {
	Name         string `json:"name"`
	CredentialID string `json:"credentialId"`
}

func (h *deviceHandlers) githubFlow(c *gin.Context) deviceapi.GitHubDeviceFlow {
	svc := h.github
	if svc == nil || !svc.Enabled() {
		h.writeGitHubDeviceErr(c, deviceapi.ErrGitHubDeviceFlowDisabled)
		return nil
	}
	return svc
}

// githubDeviceStatus reports whether "Sign in with GitHub" is available.
// GET /api/installation/credentials/github/device
func (h *deviceHandlers) githubDeviceStatus(c *gin.Context) {
	svc := h.github
	c.JSON(http.StatusOK, gin.H{"enabled": svc != nil && svc.Enabled(), "host": deviceapi.GitHubDeviceHost, "scopes": strings.Fields(deviceapi.GitHubDeviceScopes)})
}

// startGitHubDevice requests a device code. The device_code never leaves the server.
// POST /api/installation/credentials/github/device
func (h *deviceHandlers) startGitHubDevice(c *gin.Context) {
	svc := h.githubFlow(c)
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
		h.writeGitHubDeviceErr(c, err)
		return
	}
	c.JSON(http.StatusOK, out)
}

// pollGitHubDevice checks the authorization once and saves the credential on success.
// POST /api/installation/credentials/github/device/:sessionId/poll
func (h *deviceHandlers) pollGitHubDevice(c *gin.Context) {
	svc := h.githubFlow(c)
	if svc == nil {
		return
	}
	out, err := svc.Poll(c.Request.Context(), h.Owner(c), c.Param("sessionId"))
	if err != nil {
		h.writeGitHubDeviceErr(c, err)
		return
	}
	if out.Status == deviceapi.GitHubDeviceAuthorized && out.Credential != nil {
		v := out.Credential
		summary, verb := "create credential (github device flow)", "create"
		if out.Updated {
			summary, verb = "update credential (github device flow)", "update"
		}
		h.RecordAudit(c, auditapi.Record{
			Action:       auditapi.AuditActionInstallationConfig,
			ResourceType: "credential", ResourceID: v.ID, Outcome: string(auditapi.AuditOutcomeOK), Summary: summary,
			Payload: map[string]any{"type": v.Type, "provider": v.Provider, "name": v.Name, "host": v.Host, "githubLogin": out.GitHubLogin, "scopes": out.Scopes, "authMethod": "device_flow", "operation": verb},
		})
	}
	c.JSON(http.StatusOK, out)
}

// cancelGitHubDevice drops a session; it is idempotent.
// DELETE /api/installation/credentials/github/device/:sessionId
func (h *deviceHandlers) cancelGitHubDevice(c *gin.Context) {
	svc := h.githubFlow(c)
	if svc == nil {
		return
	}
	if err := svc.Cancel(c.Request.Context(), h.Owner(c), c.Param("sessionId")); err != nil {
		h.WriteCredentialError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"status": deviceapi.GitHubDeviceCancelled})
}

func (h *deviceHandlers) writeGitHubDeviceErr(c *gin.Context, err error) {
	var apiErr *deviceapi.GitHubAPIError
	switch {
	case errors.Is(err, deviceapi.ErrGitHubDeviceFlowDisabled):
		h.WriteError(c, apperr.Wrap(err, http.StatusNotFound, agentcodes.GitHubDeviceLoginDisabled, err.Error(), nil))
	case errors.Is(err, deviceapi.ErrGitHubDeviceSessionNotFound):
		h.WriteError(c, apperr.Wrap(err, http.StatusNotFound, agentcodes.DeviceLoginSessionNotFound, err.Error(), nil))
	case errors.Is(err, deviceapi.ErrGitHubDeviceTarget):
		h.WriteError(c, apperr.Wrap(err, http.StatusBadRequest, agentcodes.GitHubDeviceInvalidTarget, err.Error(), nil))
	case errors.As(err, &apiErr):
		// Preserve the upstream GitHub OAuth code in the response.
		h.WriteError(c, apperr.Wrap(err, http.StatusBadGateway, apperr.Code(apiErr.Code), apiErr.Error(), nil))
	default:
		h.WriteCredentialError(c, err)
	}
}
