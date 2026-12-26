// Package routes mounts artifact catalog, delivery and embed handlers.
package routes

import (
	"github.com/gin-gonic/gin"

	"github.com/cocofhu/grasp/plugins/artifact/httpapi"
	conversationapi "github.com/cocofhu/grasp/plugins/conversation/records/api"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/attachments"
	"github.com/cocofhu/grasp/plugins/http/mount"
	mcp "github.com/cocofhu/grasp/plugins/mcp/host"
)

type Handlers interface {
	ConversationUser() func(*gin.Context) (string, bool)
	OwnedSession(*gin.Context, string) (conversationapi.SessionRecord, bool)
	Pagination() (func(*gin.Context) (int, int, bool), func(any, int, int, int) gin.H)
	APIErrorWriter() func(*gin.Context, error)
	AuthorizeDoctor(*gin.Context) bool
	EmbedChatPage(*gin.Context)
}

type Inputs struct {
	Service attachments.Service `cap:"artifact.service"`
	MCP     *mcp.Host
}

func Mount(g mount.Groups, h Handlers, in Inputs) {
	page, envelope := h.Pagination()
	cfg := httpapi.Config{
		Artifacts: in.Service, User: h.ConversationUser(), Session: h.OwnedSession,
		Page: page, Envelope: envelope, WriteError: h.APIErrorWriter(),
	}
	httpapi.RegisterSessionArtifacts(g.Conversation, cfg)
	httpapi.RegisterArtifactCatalog(g.API, cfg)
	if g.Embed != nil {
		g.Public.GET("/embed/sessions/:sessionId/artifacts", h.EmbedChatPage)
		httpapi.RegisterEmbeddedArtifacts(g.Embed, cfg)
	}
	doctor := in.doctorHandler(h.AuthorizeDoctor, cfg.WriteError)
	g.Public.POST("/_internal/doctor/artifact-sessions", doctor)
	g.Public.DELETE("/_internal/doctor/artifact-sessions/:id", doctor)
}
