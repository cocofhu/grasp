// Package httpapi writes authorized attachment bytes to HTTP responses.
package httpapi

import (
	"bytes"
	"fmt"
	"io"
	"mime"
	"net/http"
	"path/filepath"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/cocofhu/grasp/internal/apperr"
	"github.com/cocofhu/grasp/internal/blob"
)

// Do not depend on the host's MIME database: some systems label .webm audio/webm.
var attachmentMediaTypes = map[string]string{
	".mp3": "audio/mpeg", ".wav": "audio/wav", ".ogg": "audio/ogg", ".oga": "audio/ogg",
	".m4a": "audio/mp4", ".aac": "audio/aac", ".flac": "audio/flac", ".opus": "audio/ogg",
	".mp4": "video/mp4", ".m4v": "video/mp4", ".webm": "video/webm", ".ogv": "video/ogg",
	".mov": "video/quicktime", ".avi": "video/x-msvideo", ".mkv": "video/x-matroska",
}

// Serve streams an authorized attachment with the same preview headers for
// local and remote stores.
func Serve(c *gin.Context, rc io.Reader, meta blob.Meta, redirect func(media string) bool, writeError func(*gin.Context, error)) {
	// Generic downloads may contain active documents; opening their URL must not run scripts.
	c.Header("Content-Security-Policy", "sandbox; default-src 'none'")
	c.Header("X-Content-Type-Options", "nosniff")

	header := make([]byte, 512)
	n, readErr := io.ReadFull(rc, header)
	if readErr != nil && readErr != io.EOF && readErr != io.ErrUnexpectedEOF {
		writeError(c, apperr.New(http.StatusInternalServerError, apperr.BlobReadFailed, "blob read failed", nil))
		return
	}
	header = header[:n]

	mediaType := blob.StripContentTypeParams(meta.MimeType)
	if sniffed := blob.SniffSupportedImageMIME(header); sniffed != "" {
		mediaType = sniffed
	}
	if mediaType == "" || mediaType == "application/octet-stream" {
		if inferred := attachmentMediaTypes[strings.ToLower(filepath.Ext(meta.Name))]; inferred != "" {
			mediaType = inferred
		}
	}
	if mediaType == "" {
		mediaType = "application/octet-stream"
	}
	if redirect != nil && redirect(mediaType) {
		return
	}
	c.Header("Content-Type", mediaType)
	if name := strings.TrimSpace(meta.Name); name != "" {
		c.Header("Content-Disposition", mime.FormatMediaType("inline", map[string]string{"filename": filepath.Base(name)}))
	}
	if seeker, ok := rc.(io.ReadSeeker); ok {
		if _, err := seeker.Seek(0, io.SeekStart); err != nil {
			writeError(c, apperr.Wrap(err, http.StatusInternalServerError, apperr.BlobReadFailed, "blob seek failed", nil))
			return
		}
		http.ServeContent(c.Writer, c.Request, meta.Name, time.Time{}, seeker)
		return
	}
	if meta.Size > 0 {
		c.Header("Content-Length", fmt.Sprintf("%d", meta.Size))
	}
	c.Status(http.StatusOK)
	_, _ = io.Copy(c.Writer, io.MultiReader(bytes.NewReader(header), rc))
}
