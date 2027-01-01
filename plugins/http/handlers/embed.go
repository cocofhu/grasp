package handlers

import (
	"context"

	"github.com/gin-gonic/gin"

	"github.com/cocofhu/grasp/plugins/http/handlers/internal/previewrouting"
	previewtypes "github.com/cocofhu/grasp/plugins/mcp/api/preview"
)

// directPreviewOrigin returns the active direct preview origin ("" when none).
// Only this page may frame the chat drawer.
func (h *Handlers) directPreviewOrigin(ctx context.Context, sessionID string) string {
	p := h.activePreview(ctx, sessionID)
	if p == nil || p.Mode != previewtypes.PreviewModeDirect || !h.privatePreviewBound(*p) {
		return ""
	}
	return previewrouting.OriginOf(p.DirectURL)
}

// EmbedChatPage serves the SPA for the drawer, artifact modal, and image frame.
// Only the session's registered direct preview origins may frame it.
// GET /embed/sessions/:sessionId/chat
// GET /embed/sessions/:sessionId/artifacts
// GET /embed/sessions/:sessionId/image
// GET /embed/sessions/:sessionId/demo
func (h *Handlers) EmbedChatPage(c *gin.Context) {
	previewrouting.ServeEmbedPage(c, h.directPreviewOrigin(c.Request.Context(), c.Param("sessionId")))
}

// MCPEmbedOrigin lets the sandbox learn which Grasp origin serves the drawer
// for a ticket, without consuming it.
// GET /mcp/sessions/:sessionId/embed-origin?ticket=
func (h *Handlers) MCPEmbedOrigin(c *gin.Context) {
	sessionID := c.Param("sessionId")
	if h.MCP == nil || !h.MCP.AuthorizeSession(sessionID, bearer(c.GetHeader("Authorization"))) {
		writeError(c, errAuthenticationRequired)
		return
	}
	h.Embed.Origin(c, sessionID)
}
