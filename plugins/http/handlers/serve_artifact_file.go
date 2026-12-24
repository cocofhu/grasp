package handlers

import (
	"time"

	"github.com/gin-gonic/gin"

	"github.com/cocofhu/grasp/plugins/conversation/records/api/attachments"
	transport "github.com/cocofhu/grasp/plugins/http/artifacts"
)

// ReferenceDownloadConfig supplies transport and authorization for a pinned download.
func (h *Handlers) ReferenceDownloadConfig() transport.ReferenceDownload {
	return transport.ReferenceDownload{
		Resolver: h.MCP, Files: h.Arts, Bearer: bearer, Unauthorized: errAuthenticationRequired, WriteError: writeError,
	}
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
