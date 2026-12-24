package handlers

import (
	"bytes"
	"io"
	"math"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	apperr "github.com/cocofhu/grasp/kernel/errors"
	conversationcodes "github.com/cocofhu/grasp/plugins/conversation/api/errcodes"
	storagecodes "github.com/cocofhu/grasp/plugins/storage/api/errcodes"
	"github.com/cocofhu/grasp/plugins/storage/blob"
)

// GetBlob streams a stored attachment by id (blob:{id} without the prefix).
// Image responses sniff magic bytes for Content-Type (no charset) so nosniff
// browsers can decode mislabeled history blobs. Storage bytes/meta are not rewritten.
func (h *Handlers) GetBlob(c *gin.Context) {
	h.serveBlob(c, c.Param("id"))
}

// Do not depend on the host's MIME database: some systems label .webm audio/webm.
var attachmentMediaTypes = map[string]string{
	".mp3": "audio/mpeg", ".wav": "audio/wav", ".ogg": "audio/ogg", ".oga": "audio/ogg",
	".m4a": "audio/mp4", ".aac": "audio/aac", ".flac": "audio/flac", ".opus": "audio/ogg",
	".mp4": "video/mp4", ".m4v": "video/mp4", ".webm": "video/webm", ".ogv": "video/ogg",
	".mov": "video/quicktime", ".avi": "video/x-msvideo", ".mkv": "video/x-matroska",
}

func (h *Handlers) serveBlob(c *gin.Context, id string) {
	if h.Blobs == nil {
		writeError(c, apperr.New(http.StatusServiceUnavailable, storagecodes.BlobStoreUnavailable, "blob store unavailable", nil))
		return
	}
	id = strings.TrimSpace(id)
	ref, err := blob.ParseRef("blob:" + id)
	if err != nil {
		writeError(c, apperr.New(http.StatusBadRequest, storagecodes.BlobIDInvalid, "invalid blob id", nil))
		return
	}
	rc, meta, err := h.Blobs.Open(c.Request.Context(), ref)
	if err != nil {
		writeError(c, apperr.New(http.StatusNotFound, conversationcodes.AttachmentNotFound, "blob not found", nil))
		return
	}
	defer func() { _ = rc.Close() }()
	// Generic downloads may contain active documents; opening their URL must not run scripts.
	c.Header("Content-Security-Policy", "sandbox; default-src 'none'")
	c.Header("X-Content-Type-Options", "nosniff")

	// Serve ranges directly. If-Range can downgrade to a complete response.
	if seeker, ok := rc.(io.ReadSeeker); ok && (c.Request.Method == http.MethodHead || c.GetHeader("Range") != "" && c.GetHeader("If-Range") == "") {
		writeAttachmentContent(c, seeker, meta)
		return
	}
	snapshot, cleanup, err := verifiedAttachment(rc, meta.Size)
	if err != nil {
		writeError(c, apperr.Wrap(err, http.StatusInternalServerError, storagecodes.BlobReadFailed, "blob read failed", nil))
		return
	}
	defer cleanup()
	writeAttachmentContent(c, snapshot, meta)
}

// A whole-object checksum is only known at EOF. Do not commit a successful
// response before that point, or reopen a potentially different object.
func verifiedAttachment(src io.Reader, size int64) (io.ReadSeeker, func(), error) {
	if size < 0 || size == math.MaxInt64 {
		return nil, nil, blob.ErrCorrupt
	}
	input := io.LimitReader(src, size+1)
	if size <= 1<<20 {
		data, err := io.ReadAll(input)
		if err != nil {
			return nil, nil, err
		}
		if int64(len(data)) != size {
			return nil, nil, blob.ErrCorrupt
		}
		return bytes.NewReader(data), func() {}, nil
	}
	file, err := os.CreateTemp("", "grasp-attachment-*")
	if err != nil {
		return nil, nil, err
	}
	cleanup := func() { _ = file.Close(); _ = os.Remove(file.Name()) }
	n, err := io.Copy(file, input)
	if err == nil && n != size {
		err = blob.ErrCorrupt
	}
	if err == nil {
		_, err = file.Seek(0, io.SeekStart)
	}
	if err != nil {
		cleanup()
		return nil, nil, err
	}
	return file, cleanup, nil
}

// Called only after the route has checked its existing workspace/share scope.
// Seekable stores stream byte ranges directly so media controls can seek.
func writeAttachmentContent(c *gin.Context, rc io.ReadSeeker, meta blob.Meta) {
	header := make([]byte, 512)
	n, readErr := io.ReadFull(rc, header)
	if readErr != nil && readErr != io.EOF && readErr != io.ErrUnexpectedEOF {
		writeError(c, apperr.New(http.StatusInternalServerError, storagecodes.BlobReadFailed, "blob read failed", nil))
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
	c.Header("Content-Type", mediaType)
	if name := strings.TrimSpace(meta.Name); name != "" {
		c.Header("Content-Disposition", mime.FormatMediaType("inline", map[string]string{"filename": filepath.Base(name)}))
	}
	if _, err := rc.Seek(0, io.SeekStart); err != nil {
		writeError(c, apperr.Wrap(err, http.StatusInternalServerError, storagecodes.BlobReadFailed, "blob seek failed", nil))
		return
	}
	http.ServeContent(c.Writer, c.Request, meta.Name, time.Time{}, rc)
}
