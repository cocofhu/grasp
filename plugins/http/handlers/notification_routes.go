package handlers

import (
	"github.com/gin-gonic/gin"

	notificationapi "github.com/cocofhu/grasp/plugins/conversation/notification/api"
	notificationhttp "github.com/cocofhu/grasp/plugins/conversation/notification/httpapi"
	auth "github.com/cocofhu/grasp/plugins/identity/accounts/httpapi"
)

// NotificationRouteConfig shares the session and the API error format with
// the notification routes.
func (h *Handlers) NotificationRouteConfig() notificationhttp.Config {
	return notificationhttp.Config{
		Service: func() notificationapi.Service { return h.Notifications },
		Username: func(c *gin.Context) (string, bool) {
			sess, ok := auth.GetSession(c)
			if !ok || sess == nil {
				return "", false
			}
			return sess.Username, true
		},
		WriteError: writeError, WriteErrorStatus: writeErrorStatus,
		AuthenticationRequired: errAuthenticationRequired, InvalidBody: errInvalidRequestBody,
	}
}
