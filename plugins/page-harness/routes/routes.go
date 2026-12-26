// Package routes publishes the picker and the optional drawer endpoints.
package routes

import (
	"net/http"

	"github.com/gin-gonic/gin"

	"github.com/cocofhu/grasp/plugins/http/mount"
)

type Handlers interface {
	PageHarnessScript() []byte
	EmbedChatPage(*gin.Context)
	MCPEmbedOrigin(*gin.Context)
}

func Mount(groups mount.Groups, h Handlers) {
	groups.Public.GET("/preview-pick.js", func(c *gin.Context) {
		script := h.PageHarnessScript()
		if len(script) == 0 {
			c.Status(http.StatusNotFound)
			return
		}
		c.Header("Cache-Control", "public, max-age=300")
		c.Header("Access-Control-Allow-Origin", "*")
		c.Header("Cross-Origin-Resource-Policy", "cross-origin")
		c.Data(http.StatusOK, "application/javascript; charset=utf-8", script)
	})
	if groups.Embed == nil {
		return
	}
	groups.Conversation.POST("/embed-ticket", groups.Drawer.Issue)
	groups.Public.GET("/mcp/sessions/:sessionId/embed-origin", h.MCPEmbedOrigin)
	for _, view := range []string{"chat", "image", "demo"} {
		groups.Public.GET("/embed/sessions/:sessionId/"+view, h.EmbedChatPage)
	}
	groups.Public.POST("/embed-api/session", groups.Drawer.Redeem)
	groups.Public.GET("/embed-api/origin/:sessionId", func(c *gin.Context) {
		groups.Drawer.Origin(c, c.Param("sessionId"))
	})
}
