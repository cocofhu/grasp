package httpapi

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"time"

	"github.com/cocofhu/grasp/internal/apperr"
	"github.com/cocofhu/grasp/internal/artifact"
	"github.com/cocofhu/grasp/internal/artifact/api"
	"github.com/cocofhu/grasp/internal/artifact/httpapi/transport"
	"github.com/cocofhu/grasp/internal/models"
	"github.com/gin-gonic/gin"
)

const artifactGroupingRun = "run"

type artifactRoutes struct{ transport.Config }

// ListArtifacts pages only the requesting user's conversations.
func (h *artifactRoutes) ListArtifacts(c *gin.Context) {
	user, ok := h.User(c)
	if !ok {
		return
	}
	f := api.Filter{UserID: user, SessionID: c.Query("sessionId"), Q: c.Query("q")}
	page, size, ok := h.Page(c)
	if !ok {
		return
	}
	if c.Query("groupBy") == artifactGroupingRun {
		arts, total := h.Artifacts().AllPageByRun(c.Request.Context(), f, page, size)
		c.JSON(http.StatusOK, h.Envelope(arts, int(total), page, size))
		return
	}
	arts, total := h.Artifacts().AllPage(c.Request.Context(), f, page, size)
	c.JSON(http.StatusOK, h.Envelope(arts, int(total), page, size))
}

// authorize checks every artifact, including stream and revision requests,
// without loading its content.
func (h *artifactRoutes) authorize(c *gin.Context) {
	user, ok := h.User(c)
	if !ok {
		c.Abort()
		return
	}
	if !h.Artifacts().Owned(c.Request.Context(), c.Param("id"), user) {
		h.WriteError(c, h.ArtifactNotFound)
		c.Abort()
	}
}

// ArtifactContent returns a single artifact's full record including its
// content (the list/run DTOs omit content to stay lightweight).
func (h *artifactRoutes) ArtifactContent(c *gin.Context) {
	a, ok := h.Artifacts().GetByID(c.Request.Context(), c.Param("id"))
	if !ok {
		h.WriteError(c, h.ArtifactNotFound)
		return
	}

	content := a.Content
	kind := models.ArtifactKind(a.Kind)
	if kind == models.ArtifactKindVideo || kind == models.ArtifactKindAudio || kind == models.ArtifactKindPDF || kind == models.ArtifactKindFile {
		content = ""
	}
	etag := artifactETag(content, a.SizeBytes, a.UpdatedAt)
	out := gin.H{
		"id": a.ID, "runId": a.RunID, "nodeId": a.NodeID, "sessionId": a.SessionID,
		"name": a.Name, "kind": a.Kind, "sizeBytes": a.SizeBytes,
		"mimeType": a.MimeType, "sha256": a.SHA256,
		"createdAt": a.CreatedAt, "content": content, "etag": etag,
	}
	rev := a.Revision
	if rev < 1 {
		rev = 1
	}
	out["revision"] = rev
	if !a.UpdatedAt.IsZero() {
		out["updatedAt"] = a.UpdatedAt
	}
	c.Header("ETag", etag)
	c.JSON(http.StatusOK, out)
}

// ArtifactVersions lists archived snapshots for one artifact (metadata only).
func (h *artifactRoutes) ArtifactVersions(c *gin.Context) {
	a, ok := h.Artifacts().GetByID(c.Request.Context(), c.Param("id"))
	if !ok {
		h.WriteError(c, h.ArtifactNotFound)
		return
	}
	c.JSON(http.StatusOK, h.Artifacts().ListVersions(c.Request.Context(), a.ID))
}

// ArtifactVersionContent returns one archived snapshot including its content.
func (h *artifactRoutes) ArtifactVersionContent(c *gin.Context) {
	a, ok := h.Artifacts().GetByID(c.Request.Context(), c.Param("id"))
	if !ok {
		h.WriteError(c, h.ArtifactNotFound)
		return
	}
	rev, err := strconv.Atoi(c.Param("rev"))
	if err != nil || rev < 1 {
		h.WriteError(c, apperr.New(http.StatusBadRequest, apperr.ArtifactRevisionInvalid, "invalid revision", nil))
		return
	}
	ver, ok := h.Artifacts().GetVersion(c.Request.Context(), a.ID, rev)
	if !ok {
		h.WriteError(c, apperr.New(http.StatusNotFound, apperr.ArtifactVersionNotFound, "artifact version not found", nil))
		return
	}
	kind := models.ArtifactKind(ver.Kind)
	if kind == models.ArtifactKindVideo || kind == models.ArtifactKindAudio || kind == models.ArtifactKindPDF || kind == models.ArtifactKindFile {
		ver.Content = ""
	}
	c.JSON(http.StatusOK, gin.H{
		"artifactId": ver.ArtifactID,
		"revision":   ver.Revision,
		"nodeId":     ver.NodeID,
		"kind":       ver.Kind,
		"mimeType":   ver.MimeType,
		"sha256":     ver.SHA256,
		"sizeBytes":  ver.SizeBytes,
		"createdAt":  ver.CreatedAt,
		"content":    ver.Content,
	})
}

func (h *artifactRoutes) DownloadArtifact(c *gin.Context) {
	h.ServeFile(c, true)
}

// ArtifactRaw serves browser media with native Range/HEAD support. Only safe
// preview types are inline; active documents use the existing isolated preview.
func (h *artifactRoutes) ArtifactRaw(c *gin.Context) { h.ServeFile(c, false) }

func (h *artifactRoutes) SessionArtifacts(c *gin.Context) {
	id := c.Param("id")
	if _, _, ok := h.Session(c, id); !ok {
		return
	}
	c.JSON(http.StatusOK, h.Artifacts().BySession(c.Request.Context(), id))
}

func (h *artifactRoutes) DeleteArtifact(c *gin.Context) {
	if err := h.Artifacts().DeleteByID(c.Request.Context(), c.Param("id")); err != nil {
		switch {
		case errors.Is(err, artifact.ErrNotFound):
			h.WriteError(c, h.ArtifactNotFound)
		default:
			h.WriteError(c, err)
		}
		return
	}
	c.Status(http.StatusNoContent)
}

// artifactETag preserves the historical weak validator for read clients.
func artifactETag(content string, sizeBytes int, updatedAt time.Time) string {
	sum := sha256.Sum256([]byte(content))
	size := int64(sizeBytes)
	if !updatedAt.IsZero() {
		size = updatedAt.UnixNano()
	} else if size <= 0 {
		size = int64(len(content))
	}
	return fmt.Sprintf("W/\"%d-%x\"", size, sum[:8])
}
