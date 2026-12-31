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
	"github.com/cocofhu/grasp/plugins/conversation/records/api/message"
)

const artifactGroupingSession = "session"

var errArtifactRecordNotFound = apperr.New(http.StatusNotFound, artifactcodes.ArtifactRecordNotFound, "artifact not found", nil)

func (h Config) serveFile(c *gin.Context, download bool) {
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
	if err := serveRevision(c, h.Artifacts, ref, download); err != nil {
		h.WriteError(c, err)
	}
}

// ListArtifacts pages only the requesting user's conversations.
func (h Config) ListArtifacts(c *gin.Context) {
	user, ok := h.User(c)
	if !ok {
		return
	}
	f := attachments.Filter{UserID: user, SessionID: c.Query("sessionId"), Q: c.Query("q")}
	page, size, ok := h.Page(c)
	if !ok {
		return
	}
	list := h.Artifacts.AllPage
	if c.Query("groupBy") == artifactGroupingSession {
		list = h.Artifacts.AllPageBySession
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
func (h Config) authorize(c *gin.Context) {
	user, ok := h.User(c)
	if !ok {
		c.Abort()
		return
	}
	owned, err := h.Artifacts.Owned(c.Request.Context(), c.Param("id"), user)
	if err != nil {
		h.lookupFailed(c, err)
		c.Abort()
		return
	}
	if !owned && (c.Request.Method == http.MethodGet || c.Request.Method == http.MethodHead) && h.Session != nil {
		id, found, err := h.Artifacts.ArtifactSession(c.Request.Context(), c.Param("id"))
		if err != nil {
			h.lookupFailed(c, err)
			c.Abort()
			return
		}
		if found && message.IsProjectChat(id) {
			if _, ok := h.Session(c, id); !ok {
				c.Abort()
				return
			}
			c.Header("Cache-Control", "private, no-store")
			return
		}
	}
	if !owned {
		h.WriteError(c, errArtifactRecordNotFound)
		c.Abort()
	}
}

func (h Config) lookupFailed(c *gin.Context, err error) {
	h.WriteError(c, apperr.Wrap(err, http.StatusServiceUnavailable, apperr.APIServiceUnavailable, "failed to load artifact", nil))
}

// ArtifactContent returns a single artifact's full record including its
// content (the list/session DTOs omit content to stay lightweight).
func (h Config) ArtifactContent(c *gin.Context) {
	a, found, err := h.Artifacts.GetByID(c.Request.Context(), c.Param("id"))
	if err != nil {
		h.lookupFailed(c, err)
		return
	}
	if !found {
		h.WriteError(c, errArtifactRecordNotFound)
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
func (h Config) ArtifactVersions(c *gin.Context) {
	h.versions(c, c.Param("id"))
}

func (h Config) versions(c *gin.Context, id string) {
	versions, err := h.Artifacts.ListVersions(c.Request.Context(), id)
	if err != nil {
		h.WriteError(c, apperr.Wrap(err, http.StatusServiceUnavailable, apperr.APIServiceUnavailable, "failed to load artifact versions", nil))
		return
	}
	c.JSON(http.StatusOK, versions)
}

// ArtifactVersionContent returns one archived snapshot including its content.
func (h Config) ArtifactVersionContent(c *gin.Context) {
	rev, err := strconv.Atoi(c.Param("rev"))
	if err != nil || rev < 1 {
		h.WriteError(c, apperr.New(http.StatusBadRequest, artifactcodes.ArtifactRevisionInvalid, "invalid revision", nil))
		return
	}
	ver, ok, err := h.Artifacts.GetVersion(c.Request.Context(), c.Param("id"), rev)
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

func (h Config) DownloadArtifact(c *gin.Context) {
	h.serveFile(c, true)
}

// ArtifactRaw serves browser media with native Range/HEAD support. Only safe
// preview types are inline; active documents use the existing isolated preview.
func (h Config) ArtifactRaw(c *gin.Context) { h.serveFile(c, false) }

func (h Config) SessionArtifacts(c *gin.Context) {
	id := c.Param("id")
	if _, ok := h.Session(c, id); !ok {
		return
	}
	query := attachments.SessionQuery{
		Q: c.Query("q"), Source: attachments.ArtifactSourceFilter(c.Query("source")), Cursor: c.Query("cursor"),
		IncludeReferences: true,
	}
	if raw, set := c.GetQuery("limit"); set {
		value, err := strconv.Atoi(raw)
		if err != nil || value < 1 {
			value = -1
		}
		query.Limit = value
	}
	rows, next, err := h.Artifacts.ReadablePage(c.Request.Context(), id, query)
	if errors.Is(err, attachments.ErrInvalidQuery) {
		h.WriteError(c, apperr.New(http.StatusBadRequest, apperr.RequestInvalid, "invalid artifact list query", nil))
		return
	}
	if err != nil {
		h.lookupFailed(c, err)
		return
	}
	if next != "" {
		c.Header("X-Next-Cursor", next)
	}
	c.Header("Cache-Control", "no-store")
	c.JSON(http.StatusOK, rows)
}

// EmbeddedArtifacts exposes only the current files in this drawer's own list.
// A changed head must never redirect a pinned preview to a different revision.
func (h Config) EmbeddedArtifacts(c *gin.Context) {
	id, byID := c.GetQuery("artifactId")
	raw, byRevision := c.GetQuery("revision")
	revision, err := strconv.Atoi(raw)
	if (byID || byRevision) && (id == "" || err != nil || revision < 1) {
		h.WriteError(c, apperr.New(http.StatusBadRequest, artifactcodes.ArtifactRevisionInvalid, "expected artifact ID and revision", nil))
		return
	}
	rows, ok := h.sessionRows(c)
	if !ok {
		return
	}
	if !byID {
		c.JSON(http.StatusOK, gin.H{"artifacts": rows})
		return
	}
	for _, row := range rows {
		if row.ID == id && row.Revision == revision {
			if err := serveRevision(c, h.Artifacts, attachments.FileRef{ID: id, Revision: revision}, true); err != nil {
				h.lookupFailed(c, err)
			}
			return
		}
	}
	h.WriteError(c, errArtifactRecordNotFound)
}

func (h Config) sessionRows(c *gin.Context) ([]attachments.Artifact, bool) {
	arts, err := h.Artifacts.BySession(c.Request.Context(), c.Param("id"))
	if err != nil {
		h.WriteError(c, apperr.Wrap(err, http.StatusServiceUnavailable, apperr.APIServiceUnavailable, "failed to load artifacts", nil))
		return nil, false
	}
	return arts, true
}

func (h Config) DeleteArtifact(c *gin.Context) {
	if err := h.Artifacts.DeleteByID(c.Request.Context(), c.Param("id")); err != nil {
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
