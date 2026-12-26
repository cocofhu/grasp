// Package routes owns the identity HTTP endpoints.
package routes

import (
	"github.com/gin-gonic/gin"

	audithttp "github.com/cocofhu/grasp/plugins/identity/audit/httpapi"
)

type Groups interface {
	EmbeddedSession() *gin.RouterGroup
	SessionAPI() *gin.RouterGroup
	Authenticated() *gin.RouterGroup
}

type KeyHandlers interface {
	AddSSHKey(*gin.Context)
	DeleteSSHKey(*gin.Context)
	ListSSHKeys(*gin.Context)
}

type InstallationHandlers interface {
	CreateConversationEmbedTicket(*gin.Context)
	GetInstallation(*gin.Context)
	GetSettings(*gin.Context)
	UpdateInstallation(*gin.Context)
	UpdateSettings(*gin.Context)
	AuditRouteConfig() audithttp.Config
}

type Handlers interface {
	KeyHandlers
	InstallationHandlers
}

func Mount(g Groups, h Handlers) {
	api := g.Authenticated()
	if g.EmbeddedSession() != nil {
		g.SessionAPI().POST("/embed-ticket", h.CreateConversationEmbedTicket)
	}
	api.GET("/settings", h.GetSettings)
	api.PUT("/settings", h.UpdateSettings)

	api.GET("/me/ssh-keys", h.ListSSHKeys)
	api.POST("/me/ssh-keys", h.AddSSHKey)
	api.DELETE("/me/ssh-keys/:id", h.DeleteSSHKey)

	api.GET("/installation", h.GetInstallation)
	audithttp.Register(api, h.AuditRouteConfig())
	api.PUT("/installation", h.UpdateInstallation)
	api.PATCH("/installation", h.UpdateInstallation)
}
