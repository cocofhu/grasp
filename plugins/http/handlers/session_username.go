package handlers

import (
	"strings"

	"github.com/gin-gonic/gin"

	auth "github.com/cocofhu/grasp/plugins/identity/accounts/httpapi"
)

// AuthenticatedUsername requires a signed-in account on the installation API.
func (h *Handlers) AuthenticatedUsername(c *gin.Context) (string, bool) {
	sess, ok := auth.GetSession(c)
	if !ok || sess == nil {
		writeError(c, errAuthenticationRequired)
		return "", false
	}
	username := strings.TrimSpace(sess.Username)
	if username == "" {
		writeError(c, errAuthenticationRequired)
		return "", false
	}
	return username, true
}
