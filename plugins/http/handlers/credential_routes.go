package handlers

import (
	"strings"

	"github.com/gin-gonic/gin"

	credentialhttp "github.com/cocofhu/grasp/plugins/agent/credentials/httpapi"
	auth "github.com/cocofhu/grasp/plugins/identity/accounts/httpapi"
	auditapi "github.com/cocofhu/grasp/plugins/identity/audit/api"
)

// CredentialTransport supplies the session, audit and error conventions for credential requests.
func (h *Handlers) CredentialTransport() credentialhttp.Transport {
	return credentialhttp.Transport{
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
