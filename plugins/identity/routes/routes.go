// Package routes owns the identity HTTP endpoints.
package routes

import (
	"github.com/gin-gonic/gin"

	accounthttp "github.com/cocofhu/grasp/plugins/identity/accounts/httpapi"
	audithttp "github.com/cocofhu/grasp/plugins/identity/audit/httpapi"
)

type Groups interface {
	Authenticated() *gin.RouterGroup
}

type Handlers interface {
	SSHKeyRoutes() accounthttp.KeyHandlers
	GetInstallation(*gin.Context)
	GetSettings(*gin.Context)
	UpdateInstallation(*gin.Context)
	UpdateSettings(*gin.Context)
	AuditRouteConfig() audithttp.Config
}

func Mount(g Groups, h Handlers) {
	api := g.Authenticated()
	api.GET("/settings", h.GetSettings)
	api.PUT("/settings", h.UpdateSettings)

	keys := h.SSHKeyRoutes()
	api.GET("/me/ssh-keys", keys.ListSSHKeys)
	api.POST("/me/ssh-keys", keys.AddSSHKey)
	api.DELETE("/me/ssh-keys/:id", keys.DeleteSSHKey)

	api.GET("/installation", h.GetInstallation)
	audithttp.Register(api, h.AuditRouteConfig())
	api.PUT("/installation", h.UpdateInstallation)
	api.PATCH("/installation", h.UpdateInstallation)
}
