// Package routes mounts picker claims and authenticated reference downloads.
package routes

import (
	"net/http"

	"github.com/gin-gonic/gin"

	"github.com/cocofhu/grasp/plugins/http/mount"
)

type Handlers interface {
	LaunchReferenceScope(*gin.Context)
	ConversationReferenceScope(*gin.Context)
	MCPReferenceArtifact(*gin.Context)
}

func Mount(g mount.Groups, h Handlers) {
	g.Claim(g.API, http.MethodGet, "/conversations/references/search", h.LaunchReferenceScope)
	g.Claim(g.Conversation, http.MethodGet, "/references/search", h.ConversationReferenceScope)
	g.Claim(g.Embed, http.MethodGet, "/references/search", h.ConversationReferenceScope)
	g.Public.GET("/mcp/sessions/:sessionId/references/:refId", h.MCPReferenceArtifact)
}
