// Package routes mounts artifact catalog, delivery and embed handlers.
package routes

import (
	"github.com/gin-gonic/gin"

	"github.com/cocofhu/grasp/plugins/artifact/httpapi"
	transport "github.com/cocofhu/grasp/plugins/http/artifacts"
	"github.com/cocofhu/grasp/plugins/http/mount"
)

type Handlers interface {
	ArtifactRouteConfig() transport.Config
	ConversationEmbedArtifacts(*gin.Context)
	EmbedChatPage(*gin.Context)
	DoctorArtifactSession(*gin.Context)
}

func Mount(g mount.Groups, h Handlers) {
	cfg := h.ArtifactRouteConfig()
	httpapi.RegisterSessionArtifacts(g.Conversation, cfg)
	httpapi.RegisterArtifactCatalog(g.API, cfg)
	g.Public.GET("/embed/sessions/:sessionId/artifacts", h.EmbedChatPage)
	g.Embed.GET("/artifacts", h.ConversationEmbedArtifacts)
	g.Public.POST("/_internal/doctor/artifact-sessions", h.DoctorArtifactSession)
	g.Public.DELETE("/_internal/doctor/artifact-sessions/:id", h.DoctorArtifactSession)
}
