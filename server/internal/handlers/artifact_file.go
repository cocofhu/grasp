package handlers

import (
	"errors"
	"net/http"
	"strconv"

	"github.com/cocofhu/grasp/internal/apperr"
	"github.com/cocofhu/grasp/internal/artifact/api"
	"github.com/cocofhu/grasp/internal/artifact/httpapi/transport"
	"github.com/cocofhu/grasp/internal/engine"
	"github.com/cocofhu/grasp/internal/mcp"
	"github.com/cocofhu/grasp/internal/models"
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
	id, rev, err := h.MCP.ResolveArtifactReference(c.Param("runId"), bearer(c.GetHeader("Authorization")), c.Param("refId"))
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
		Run:       func(id string) (models.Run, bool) { return h.Runs.Get(id) },
		Save: func(runID, name, content, ifMatch, actor string) (*engine.RunArtifactSaveResult, error) {
			return h.Eng.SaveRunArtifact(runID, name, content, ifMatch, actor)
		},
		Actor: h.auditActorFromContext, ServeFile: h.serveArtifactFile,
		Page: func(c *gin.Context) (int, int, bool) {
			page, ok := parsePagination(c)
			return page.Page, page.PageSize, ok
		},
		Envelope: paginatedResponse, Attachment: contentDispositionAttachment,
		WriteError: writeError, WriteErrorStatus: writeErrorStatus,
		WriteCodedError: writeCodedError, WritePublicError: writePublicError,
		ArtifactNotFound: errArtifactRecordNotFound, RunNotFound: errRunNotFound,
	}
}
