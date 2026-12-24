package httpapi

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"time"

	"github.com/gin-gonic/gin"

	apperr "github.com/cocofhu/grasp/kernel/errors"
	artifactcodes "github.com/cocofhu/grasp/plugins/artifact/api/errcodes"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/attachments"
	transport "github.com/cocofhu/grasp/plugins/http/artifacts"
)

const artifactGroupingSession = "session"

type artifactRoutes struct{ transport.Config }

var errArtifactRecordNotFound = apperr.New(http.StatusNotFound, artifactcodes.ArtifactRecordNotFound, "artifact not found", nil)

func (h *artifactRoutes) serveFile(c *gin.Context, download bool) {
	var revision int
	if raw := c.Query("revision"); raw != "" {
		value, err := strconv.Atoi(raw)
		if err != nil || value < 1 {
			h.WriteError(c, apperr.New(http.StatusBadRequest, artifactcodes.ArtifactRevisionInvalid, "The artifact revision must be a positive integer", nil))
			return
		}
		revision = value
	}
	ref := attachments.FileRef{ID: c.Param("id"), Revision: revision}
	file, err := h.Artifacts().OpenFile(c.Request.Context(), ref)
	if err != nil {
		h.WriteError(c, err)
		return
	}
	defer func() { _ = file.Reader.Close() }()
	transport.ServeOpenedArtifact(c, file, download)
}

// ListArtifacts pages only the requesting user's conversations.
func (h *artifactRoutes) ListArtifacts(c *gin.Context) {
	user, ok := h.User(c)
	if !ok {
		return
	}
	f := attachments.Filter{UserID: user, SessionID: c.Query("sessionId"), Q: c.Query("q")}
	page, size, ok := h.Page(c)
	if !ok {
		return
	}
	list := h.Artifacts().AllPage
	if c.Query("groupBy") == artifactGroupingSession {
		list = h.Artifacts().AllPageBySession
	}
	arts, total, err := list(c.Request.Context(), f, page, size)
	if err != nil {
		h.WriteError(c, apperr.Wrap(err, http.StatusServiceUnavailable, apperr.APIServiceUnavailable, "failed to load artifacts", nil))
		return
	}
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
	owned, err := h.Artifacts().Owned(c.Request.Context(), c.Param("id"), user)
	if err != nil {
		h.lookupFailed(c, err)
		c.Abort()
		return
	}
	if !owned {
		h.WriteError(c, errArtifactRecordNotFound)
		c.Abort()
	}
}

func (h *artifactRoutes) lookupFailed(c *gin.Context, err error) {
	h.WriteError(c, apperr.Wrap(err, http.StatusServiceUnavailable, apperr.APIServiceUnavailable, "failed to load artifact", nil))
}

func (h *artifactRoutes) current(c *gin.Context) (attachments.Artifact, bool) {
	a, found, err := h.Artifacts().GetByID(c.Request.Context(), c.Param("id"))
	if err != nil {
		h.lookupFailed(c, err)
		return attachments.Artifact{}, false
	}
	if !found {
		h.WriteError(c, errArtifactRecordNotFound)
	}
	return a, found
}

// ArtifactContent returns a single artifact's full record including its
// content (the list/session DTOs omit content to stay lightweight).
func (h *artifactRoutes) ArtifactContent(c *gin.Context) {
	a, ok := h.current(c)
	if !ok {
		return
	}

	content := a.Content
	kind := attachments.ArtifactKind(a.Kind)
	if kind == attachments.ArtifactKindVideo || kind == attachments.ArtifactKindAudio || kind == attachments.ArtifactKindPDF || kind == attachments.ArtifactKindFile {
		content = ""
	}
	etag := artifactETag(content, a.SizeBytes, a.UpdatedAt)
	out := gin.H{
		"id": a.ID, "sessionId": a.SessionID,
		"name": a.Name, "kind": a.Kind, "sizeBytes": a.SizeBytes,
		"mimeType": a.MimeType, "sha256": a.SHA256,
		"createdAt": a.CreatedAt, "content": content, "etag": etag,
	}
	rev := a.Revision
	out["revision"] = rev
	if !a.UpdatedAt.IsZero() {
		out["updatedAt"] = a.UpdatedAt
	}
	c.Header("ETag", etag)
	c.JSON(http.StatusOK, out)
}

// ArtifactVersions lists archived snapshots for one artifact (metadata only).
func (h *artifactRoutes) ArtifactVersions(c *gin.Context) {
	a, ok := h.current(c)
	if !ok {
		return
	}
	versions, err := h.Artifacts().ListVersions(c.Request.Context(), a.ID)
	if err != nil {
		h.WriteError(c, apperr.Wrap(err, http.StatusServiceUnavailable, apperr.APIServiceUnavailable, "failed to load artifact versions", nil))
		return
	}
	c.JSON(http.StatusOK, versions)
}

// ArtifactVersionContent returns one archived snapshot including its content.
func (h *artifactRoutes) ArtifactVersionContent(c *gin.Context) {
	a, ok := h.current(c)
	if !ok {
		return
	}
	rev, err := strconv.Atoi(c.Param("rev"))
	if err != nil || rev < 1 {
		h.WriteError(c, apperr.New(http.StatusBadRequest, artifactcodes.ArtifactRevisionInvalid, "invalid revision", nil))
		return
	}
	ver, ok, err := h.Artifacts().GetVersion(c.Request.Context(), a.ID, rev)
	if err != nil {
		h.lookupFailed(c, err)
		return
	}
	if !ok {
		h.WriteError(c, apperr.New(http.StatusNotFound, artifactcodes.ArtifactVersionNotFound, "artifact version not found", nil))
		return
	}
	kind := attachments.ArtifactKind(ver.Kind)
	if kind == attachments.ArtifactKindVideo || kind == attachments.ArtifactKindAudio || kind == attachments.ArtifactKindPDF || kind == attachments.ArtifactKindFile {
		ver.Content = ""
	}
	c.JSON(http.StatusOK, gin.H{
		"artifactId": ver.ArtifactID,
		"revision":   ver.Revision,
		"sessionId":  ver.SessionID,
		"kind":       ver.Kind,
		"mimeType":   ver.MimeType,
		"sha256":     ver.SHA256,
		"sizeBytes":  ver.SizeBytes,
		"createdAt":  ver.CreatedAt,
		"content":    ver.Content,
	})
}

func (h *artifactRoutes) DownloadArtifact(c *gin.Context) {
	h.serveFile(c, true)
}

// ArtifactRaw serves browser media with native Range/HEAD support. Only safe
// preview types are inline; active documents use the existing isolated preview.
func (h *artifactRoutes) ArtifactRaw(c *gin.Context) { h.serveFile(c, false) }

func (h *artifactRoutes) SessionArtifacts(c *gin.Context) {
	id := c.Param("id")
	if _, _, ok := h.Session(c, id); !ok {
		return
	}
	if rows, ok := h.sessionRows(c); ok {
		c.JSON(http.StatusOK, rows)
	}
}

// EmbeddedArtifacts lists a session already authorized by the embed middleware.
func (h *artifactRoutes) EmbeddedArtifacts(c *gin.Context) {
	if rows, ok := h.sessionRows(c); ok {
		c.JSON(http.StatusOK, gin.H{"artifacts": rows})
	}
}

func (h *artifactRoutes) sessionRows(c *gin.Context) ([]attachments.Artifact, bool) {
	arts, err := h.Artifacts().BySession(c.Request.Context(), c.Param("id"))
	if err != nil {
		h.WriteError(c, apperr.Wrap(err, http.StatusServiceUnavailable, apperr.APIServiceUnavailable, "failed to load artifacts", nil))
		return nil, false
	}
	return arts, true
}

func (h *artifactRoutes) DeleteArtifact(c *gin.Context) {
	if err := h.Artifacts().DeleteByID(c.Request.Context(), c.Param("id")); err != nil {
		switch {
		case errors.Is(err, attachments.ErrNotFound):
			h.WriteError(c, errArtifactRecordNotFound)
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
