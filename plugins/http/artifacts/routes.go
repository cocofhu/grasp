// Package transport preserves the shared HTTP conventions used by the artifact routes.
package transport

import (
	"mime"
	"net/http"
	"path/filepath"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/cocofhu/grasp/plugins/conversation/records/api/attachments"
	mcp "github.com/cocofhu/grasp/plugins/mcp/host"
)

// Config binds the existing HTTP writers and dependencies to the artifact routes.
type Config struct {
	AuthorizeDoctor func(*gin.Context) bool
	MCP             interface {
		AddToolScope(mcp.ScopeSource, []string)
		ReleaseSession(string, string)
	}
	Artifacts func() attachments.Service
	User      func(*gin.Context) (string, bool)
	Session   func(c *gin.Context, id string) (title string, created time.Time, ok bool)
	ServeFile func(*gin.Context, bool)

	Page       func(*gin.Context) (page, pageSize int, ok bool)
	Envelope   func(items any, total, page, pageSize int) gin.H
	Attachment func(string) string

	WriteError       func(*gin.Context, error)
	ArtifactNotFound error
}

// ServeOpenedArtifact writes the same file response for every artifact entry point.
func ServeOpenedArtifact(c *gin.Context, file attachments.File, download bool) {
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
	c.Header("Cache-Control", "private, no-cache")
	if file.SHA256 != "" {
		c.Header("ETag", "\""+file.SHA256+"\"")
	}
	http.ServeContent(c.Writer, c.Request, name, file.Artifact.UpdatedAt, file.Reader)
}
