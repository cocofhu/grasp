package handlers

import (
	"strings"

	auth "github.com/cocofhu/grasp/plugins/identity/accounts/httpapi"

	"github.com/gin-gonic/gin"
)

func (h *Handlers) notificationUsername(c *gin.Context) (string, bool) {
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
