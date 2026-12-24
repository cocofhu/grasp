package handlers

import (
	"errors"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/cocofhu/grasp/plugins/conversation/records/api/attachments"
	transport "github.com/cocofhu/grasp/plugins/http/artifacts"
	mcp "github.com/cocofhu/grasp/plugins/mcp/host"
)

// MCPReferenceArtifact streams the revision pinned to the destination session.
func (h *Handlers) MCPReferenceArtifact(c *gin.Context, missing, unavailable error) {
	if h.MCP == nil || h.Arts == nil {
		writeError(c, unavailable)
		return
	}
	id, rev, err := h.MCP.ResolveArtifactReference(c.Request.Context(), c.Param("sessionId"), bearer(c.GetHeader("Authorization")), c.Param("refId"))
	if errors.Is(err, mcp.ErrUnauthorized) {
		writeError(c, errAuthenticationRequired)
		return
	}
	if err != nil {
		writeError(c, missing)
		return
	}
	file, err := h.Arts.OpenFile(c.Request.Context(), attachments.FileRef{ID: id, Revision: rev})
	if err != nil {
		writeError(c, err)
		return
	}
	defer func() { _ = file.Reader.Close() }()
	transport.ServeOpenedArtifact(c, file, true)
}

// ArtifactRouteConfig reuses the same application dependencies and HTTP writers as the other entry points.
func (h *Handlers) ArtifactRouteConfig() transport.Config {
	return transport.Config{
		MCP: h.MCP, AuthorizeDoctor: authorizeDoctor,
		Artifacts: func() attachments.Service { return h.Arts },
		User:      h.conversationReady,
		Session: func(c *gin.Context, id string) (string, time.Time, bool) {
			user, ok := h.conversationReady(c)
			if !ok {
				return "", time.Time{}, false
			}
			session, err := h.Conversation.SessionRecord(id, user)
			if err != nil {
				writeError(c, err)
				return "", time.Time{}, false
			}
			return session.Title, session.CreatedAt, true
		},
		Page:     parsePage,
		Envelope: paginatedResponse, Attachment: contentDispositionAttachment,
		WriteError: writeError,
	}
}
