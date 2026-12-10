// Package transport preserves the shared HTTP conventions used by the artifact routes.
package transport

import (
	"mime"
	"net/http"
	"path/filepath"
	"strings"

	"github.com/cocofhu/grasp/internal/apperr"
	"github.com/cocofhu/grasp/internal/artifact/api"
	auditapi "github.com/cocofhu/grasp/internal/audit/api"
	"github.com/cocofhu/grasp/internal/engine"
	"github.com/cocofhu/grasp/internal/filestore"
	"github.com/cocofhu/grasp/internal/models"
	"github.com/gin-gonic/gin"
)

// Config binds the existing HTTP writers and dependencies to the artifact routes.
type Config struct {
	Artifacts func() api.Service
	Run       func(string) (models.Run, bool)
	Save      func(runID, name, content, ifMatch, actor string) (*engine.RunArtifactSaveResult, error)
	Actor     func(*gin.Context) auditapi.Actor
	ServeFile func(*gin.Context, bool)

	Page       func(*gin.Context) (page, pageSize int, ok bool)
	Envelope   func(items any, total, page, pageSize int) gin.H
	Attachment func(string) string

	WriteError       func(*gin.Context, error)
	WriteErrorStatus func(*gin.Context, int, error)
	WriteCodedError  func(*gin.Context, *apperr.Error, gin.H)
	WritePublicError func(*gin.Context, *apperr.Error, gin.H)
	ArtifactNotFound error
	RunNotFound      error
}

// ServeOpenedArtifact writes the same file response for every artifact entry point.
func ServeOpenedArtifact(c *gin.Context, file api.File, download, allowRedirect bool) {
	if allowRedirect && (download || filestore.SafeInlineMedia(file.MimeType)) {
		options := filestore.DownloadOptions(file.Artifact.Name, file.MimeType, !download)
		if filestore.RedirectDownload(c.Writer, c.Request, func() (string, error) {
			return filestore.PresignReader(c.Request.Context(), file.Reader, options)
		}) {
			return
		}
	}
	disposition := "inline"
	media := file.MimeType
	kind := models.ArtifactKind(file.Artifact.Kind)
	if download && file.Artifact.MimeType == "" && kind != models.ArtifactKindImage {
		media = "application/octet-stream"
	}
	safeInline := media == "image/png" || media == "image/jpeg" || media == "image/webp" || media == "image/gif" || media == "application/pdf" || strings.HasPrefix(media, "video/") || strings.HasPrefix(media, "audio/") || media == "text/plain"
	if download || !safeInline {
		disposition = "attachment"
	}
	name := filepath.Base(strings.ReplaceAll(file.Artifact.Name, "\\", "/"))
	c.Header("Content-Type", media)
	c.Header("Content-Disposition", mime.FormatMediaType(disposition, map[string]string{"filename": name}))
	c.Header("X-Content-Type-Options", "nosniff")
	if media == "application/pdf" && !download {
		c.Header("Content-Security-Policy", "default-src 'none'; object-src 'self'; frame-ancestors 'self'")
	} else {
		c.Header("Content-Security-Policy", "sandbox; default-src 'none'")
	}
	c.Header("Cache-Control", "private, no-cache")
	if file.SHA256 != "" {
		c.Header("ETag", "\""+file.SHA256+"\"")
	}
	http.ServeContent(c.Writer, c.Request, name, file.Artifact.UpdatedAt, file.Reader)
}
