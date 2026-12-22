// Package routes mounts artifact catalog, delivery and embed handlers.
package routes

import (
	"github.com/cocofhu/grasp/plugins/http/mount"
	"github.com/gin-gonic/gin"
)

type Handlers interface {
	RegisterSessionArtifacts(gin.IRoutes)
	RegisterArtifactCatalog(gin.IRoutes)
	ConversationEmbedArtifacts(*gin.Context)
	EmbedChatPage(*gin.Context)
	DoctorArtifactSession(*gin.Context)
}

func Mount(g mount.Groups, h Handlers) {
	h.RegisterSessionArtifacts(g.Conversation)
	h.RegisterArtifactCatalog(g.API)
	g.Public.GET("/embed/sessions/:sessionId/artifacts", h.EmbedChatPage)
	g.Embed.GET("/artifacts", h.ConversationEmbedArtifacts)
	g.Public.POST("/_internal/doctor/artifact-sessions", h.DoctorArtifactSession)
	g.Public.DELETE("/_internal/doctor/artifact-sessions/:id", h.DoctorArtifactSession)
}
