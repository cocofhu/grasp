// Package routes binds comparisons to the authenticated conversation group.
package routes

import (
	"github.com/cocofhu/grasp/internal/http/api"
	"github.com/gin-gonic/gin"
)

type Handlers interface{ ConversationWorkspaceChanges(*gin.Context) }

func Mount(g api.Groups, h Handlers) {
	g.Conversation.GET("/changes", h.ConversationWorkspaceChanges)
	g.Conversation.POST("/changes/refresh", h.ConversationWorkspaceChanges)
	g.Conversation.GET("/changes/:snapshotId/files/:fileId", h.ConversationWorkspaceChanges)
}
