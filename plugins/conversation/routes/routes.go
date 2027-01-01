// Package routes owns the conversation HTTP endpoints.
package routes

import (
	"github.com/gin-gonic/gin"

	notificationapi "github.com/cocofhu/grasp/plugins/conversation/notification/api"
	notificationhttp "github.com/cocofhu/grasp/plugins/conversation/notification/httpapi"
	statusapi "github.com/cocofhu/grasp/plugins/conversation/platformstatus/api"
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
	WriteStatsError(*gin.Context, error)
	AuthenticatedUsername(*gin.Context) (string, bool)
	APIErrorWriter() func(*gin.Context, error)
}

type SessionHandlers interface {
	CreateConversation(*gin.Context)
	DeleteConversation(*gin.Context)
	GetConversation(*gin.Context)
	ListConversationMessages(*gin.Context)
	SearchConversationMessages(*gin.Context)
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
	Notifications  notificationapi.Service `cap:"conversation.notifications"`
}

func Mount(g Groups, h Handlers, in Inputs) {
	api, session := g.Authenticated(), g.SessionAPI()
	api.GET("/stats/platform-status", platformStatus(in.PlatformStatus, h.WriteStatsError))
	notificationhttp.Register(api, notificationhttp.Config{
		Service: in.Notifications, Username: h.AuthenticatedUsername, WriteError: h.APIErrorWriter(),
	})
	api.GET("/conversations", h.ListConversations)
	api.POST("/conversations", h.CreateConversation)
	api.POST("/conversations/search", h.SearchConversationMessages)
	session.GET("", h.GetConversation)
	session.PATCH("", h.PatchConversation)
	session.DELETE("", h.DeleteConversation)
	session.GET("/messages", h.ListConversationMessages)
	session.GET("/resources", h.GetConversationResources)
	session.GET("/task-info", h.GetConversationTaskInfo)
	session.GET("/env", h.GetConversationEnv)
	if embed := g.EmbeddedSession(); embed != nil {
		embed.GET("", h.GetConversation)
		embed.GET("/messages", h.ListConversationMessages)
		embed.GET("/messages/:messageId/blobs/:blobId", h.ConversationEmbedAttachment)
	}
}
