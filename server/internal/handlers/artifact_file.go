package handlers

import (
	"errors"
	"net/http"
	"strconv"
	"time"

	"github.com/cocofhu/grasp/internal/apperr"
	"github.com/cocofhu/grasp/internal/artifact/api"
	"github.com/cocofhu/grasp/internal/artifact/httpapi/transport"
	"github.com/cocofhu/grasp/internal/mcp"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

func artifactRevisionQuery(c *gin.Context) (int, bool) {
	raw := c.Query("revision")
	if raw == "" {
		return 0, true
	}
	rev, err := strconv.Atoi(raw)
	if err != nil || rev < 1 {
		writeLegacyError(c, apperr.New(http.StatusBadRequest, apperr.ArtifactRevisionInvalid, "The artifact revision must be a positive integer", nil), "invalid_revision", nil)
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
		writePublicError(c, apperr.New(http.StatusServiceUnavailable, apperr.ArtifactFileUnavailable, "The artifact file is unavailable", nil), nil)
		return
	}
	id, rev, err := h.MCP.ResolveArtifactReference(c.Param("sessionId"), bearer(c.GetHeader("Authorization")), c.Param("refId"))
	if errors.Is(err, mcp.ErrUnauthorized) {
		writeError(c, errAuthenticationRequired)
		return
	}
	if err != nil {
		writeLegacyError(c, errArtifactRecordNotFound, "artifact_not_found", nil)
		return
	}
	h.serveArtifactVersion(c, id, rev, true)
}

func (h *Handlers) serveArtifactVersion(c *gin.Context, id string, rev int, download bool) {
	file, err := h.Arts.OpenFile(c.Request.Context(), api.FileRef{ID: id, Revision: rev})
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			writeLegacyError(c, errArtifactRecordNotFound, "artifact_not_found", nil)
		} else {
			writePublicError(c, apperr.New(http.StatusServiceUnavailable, apperr.ArtifactFileUnavailable, "The artifact file is unavailable", nil), nil)
		}
		return
	}
	defer func() { _ = file.Reader.Close() }()
	transport.ServeOpenedArtifact(c, file, download)
}

// ArtifactRouteConfig reuses the same application dependencies and HTTP writers as the other entry points.
func (h *Handlers) ArtifactRouteConfig() transport.Config {
	return transport.Config{
		Artifacts: func() api.Service { return h.Arts },
		User:      h.soloReady,
		Session: func(c *gin.Context, id string) (string, time.Time, bool) {
			user, ok := h.soloReady(c)
			if !ok {
				return "", time.Time{}, false
			}
			session, err := h.Solo.SessionRecord(id, user)
			if err != nil {
				writeError(c, err)
				return "", time.Time{}, false
			}
			return session.Title, session.CreatedAt, true
		},
		ServeFile: h.serveArtifactFile,
		Page:      parsePage,
		Envelope:  paginatedResponse, Attachment: contentDispositionAttachment,
		WriteError: writeError, WritePublicError: writePublicError,
		ArtifactNotFound: errArtifactRecordNotFound,
	}
}
