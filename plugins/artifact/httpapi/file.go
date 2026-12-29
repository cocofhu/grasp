package httpapi

import (
	"mime"
	"net/http"
	"path/filepath"
	"strings"

	"github.com/gin-gonic/gin"

	"github.com/cocofhu/grasp/plugins/conversation/records/api/attachments"
)

// Downloads serves a revision already authorized by the calling route.
type Downloads struct {
	Files attachments.Files
}

// Download uses the caller's pinned revision, ignoring the request query.
func (d Downloads) Download(c *gin.Context, ref attachments.FileRef) error {
	return serveRevision(c, d.Files, ref, true)
}

func serveRevision(c *gin.Context, files attachments.Files, ref attachments.FileRef, download bool) error {
	file, err := files.OpenFile(c.Request.Context(), ref)
	if err != nil {
		return err
	}
	serveOpenFile(c, file, download)
	return nil
}

func serveOpenFile(c *gin.Context, file attachments.File, download bool) {
	defer func() { _ = file.Reader.Close() }()

	disposition := "inline"
	media := file.MimeType
	kind := attachments.ArtifactKind(file.Artifact.Kind)
	if download && file.Artifact.MimeType == "" && kind != attachments.ArtifactKindImage {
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
	// A shared session may already require no-store for a delegated read.
	if c.Writer.Header().Get("Cache-Control") == "" {
		c.Header("Cache-Control", "private, no-cache")
	}
	if file.SHA256 != "" {
		c.Header("ETag", "\""+file.SHA256+"\"")
	}
	http.ServeContent(c.Writer, c.Request, name, file.Artifact.UpdatedAt, file.Reader)
}
