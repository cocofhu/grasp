// Package routes owns the conversation HTTP endpoints.
package routes

import (
	"github.com/gin-gonic/gin"

	notificationhttp "github.com/cocofhu/grasp/plugins/conversation/notification/httpapi"
	statusapi "github.com/cocofhu/grasp/plugins/conversation/platformstatus/api"
	reportinghttp "github.com/cocofhu/grasp/plugins/conversation/reporting/httpapi"
)

type Groups interface {
	Authenticated() *gin.RouterGroup
	SessionAPI() *gin.RouterGroup
	EmbeddedSession() *gin.RouterGroup
}

type EmbedHandlers interface {
	ConversationEmbedAttachment(*gin.Context)
}

type ActivityHandlers interface {
	GetConversationEnv(*gin.Context)
	GetConversationResources(*gin.Context)
	GetConversationTaskInfo(*gin.Context)
	APIErrorWriter() func(*gin.Context, error)
	ReportingRouteConfig() reportinghttp.Config
	NotificationRouteConfig() notificationhttp.Config
}

type SessionHandlers interface {
	CreateConversation(*gin.Context)
	DeleteConversation(*gin.Context)
	GetConversation(*gin.Context)
	ListConversationMessages(*gin.Context)
	ListConversations(*gin.Context)
	PatchConversation(*gin.Context)
}

type Handlers interface {
	EmbedHandlers
	ActivityHandlers
	SessionHandlers
}

type Inputs struct {
	PlatformStatus statusapi.Reader
}

func Mount(g Groups, h Handlers, in Inputs) {
	api, session, conversationEmbed := g.Authenticated(), g.SessionAPI(), g.EmbeddedSession()
	reportinghttp.Register(api, h.ReportingRouteConfig())
	api.GET("/stats/platform-status", platformStatus(in.PlatformStatus, h.APIErrorWriter()))
	notificationhttp.Register(api, h.NotificationRouteConfig())
	api.GET("/conversations", h.ListConversations)
	api.POST("/conversations", h.CreateConversation)
	session.GET("", h.GetConversation)
	session.PATCH("", h.PatchConversation)
	session.DELETE("", h.DeleteConversation)
	session.GET("/messages", h.ListConversationMessages)
	session.GET("/resources", h.GetConversationResources)
	session.GET("/task-info", h.GetConversationTaskInfo)
	session.GET("/env", h.GetConversationEnv)
	conversationEmbed.GET("", h.GetConversation)
	conversationEmbed.GET("/messages", h.ListConversationMessages)
	conversationEmbed.GET("/messages/:messageId/blobs/:blobId", h.ConversationEmbedAttachment)
}
