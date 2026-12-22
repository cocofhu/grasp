package handlers

import (
	"errors"
	artifacthttpapi "github.com/cocofhu/grasp/internal/artifact/httpapi"
	"net/http"
	"strconv"
	"time"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"

	"github.com/cocofhu/grasp/internal/apperr"
	artifactapi "github.com/cocofhu/grasp/internal/artifact/api"
	"github.com/cocofhu/grasp/internal/artifact/httpapi/transport"
	"github.com/cocofhu/grasp/internal/mcp"
)

func artifactRevisionQuery(c *gin.Context) (int, bool) {
	raw := c.Query("revision")
	if raw == "" {
		return 0, true
	}
	rev, err := strconv.Atoi(raw)
	if err != nil || rev < 1 {
		writeError(c, apperr.New(http.StatusBadRequest, apperr.ArtifactRevisionInvalid, "The artifact revision must be a positive integer", nil))
		return 0, false
	}
	return rev, true
}

func (h *Handlers) serveArtifactFile(c *gin.Context, download bool) {
	rev, ok := artifactRevisionQuery(c)
	if !ok {
		return
	}
	h.serveArtifactVersion(c, c.Param("id"), rev, download)
}

// MCPReferenceArtifact streams the same version exposed by read_reference.
func (h *Handlers) MCPReferenceArtifact(c *gin.Context) {
	if h.MCP == nil || h.Arts == nil {
		writeError(c, apperr.New(http.StatusServiceUnavailable, apperr.ArtifactFileUnavailable, "The artifact file is unavailable", nil))
		return
	}
	id, rev, err := h.MCP.ResolveArtifactReference(c.Param("sessionId"), bearer(c.GetHeader("Authorization")), c.Param("refId"))
	if errors.Is(err, mcp.ErrUnauthorized) {
		writeError(c, errAuthenticationRequired)
		return
	}
	if err != nil {
		writeError(c, errArtifactRecordNotFound)
		return
	}
	h.serveArtifactVersion(c, id, rev, true)
}

func (h *Handlers) serveArtifactVersion(c *gin.Context, id string, rev int, download bool) {
	file, err := h.Arts.OpenFile(c.Request.Context(), artifactapi.FileRef{ID: id, Revision: rev})
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			writeError(c, errArtifactRecordNotFound)
		} else {
			writeError(c, apperr.New(http.StatusServiceUnavailable, apperr.ArtifactFileUnavailable, "The artifact file is unavailable", nil))
		}
		return
	}
	defer func() { _ = file.Reader.Close() }()
	transport.ServeOpenedArtifact(c, file, download)
}

// ArtifactRouteConfig reuses the same application dependencies and HTTP writers as the other entry points.
func (h *Handlers) ArtifactRouteConfig() transport.Config {
	return transport.Config{
		Artifacts: func() artifactapi.Service { return h.Arts },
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
		ServeFile: h.serveArtifactFile,
		Page:      parsePage,
		Envelope:  paginatedResponse, Attachment: contentDispositionAttachment,
		WriteError:       writeError,
		ArtifactNotFound: errArtifactRecordNotFound,
	}
}

func (h *Handlers) RegisterSessionArtifacts(r gin.IRoutes) {
	artifacthttpapi.RegisterSessionArtifacts(r, h.ArtifactRouteConfig())
}
func (h *Handlers) RegisterArtifactCatalog(r gin.IRoutes) {
	artifacthttpapi.RegisterArtifactCatalog(r, h.ArtifactRouteConfig())
}
