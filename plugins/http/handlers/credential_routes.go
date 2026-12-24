package handlers

import (
	"strings"

	"github.com/gin-gonic/gin"

	deviceapi "github.com/cocofhu/grasp/plugins/agent/credentials/api/device"
	credentialhttp "github.com/cocofhu/grasp/plugins/agent/credentials/httpapi"
	auth "github.com/cocofhu/grasp/plugins/identity/accounts/httpapi"
	auditapi "github.com/cocofhu/grasp/plugins/identity/audit/api"
)

// CredentialDeviceRouteConfig shares session ownership, auditing, and error mapping with device login.
func (h *Handlers) CredentialDeviceRouteConfig() credentialhttp.DeviceConfig {
	return credentialhttp.DeviceConfig{
		GitHub: func() deviceapi.GitHubDeviceFlow { return h.GitHubDevice },
		Codex:  func() deviceapi.CodexDeviceFlow { return h.CodexDevice },
		Owner: func(c *gin.Context) string {
			if sess, ok := auth.GetSession(c); ok && sess != nil {
				return strings.TrimSpace(sess.Username)
			}
			return ""
		},
		RecordAudit: func(c *gin.Context, record auditapi.Record) {
			record.Actor = h.auditActorFromContext(c)
			h.recordAudit(record)
		},
		WriteError: writeError, WriteCredentialError: writeCredentialErr, InvalidBody: errInvalidRequestBody,
	}
}
