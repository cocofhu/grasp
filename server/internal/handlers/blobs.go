package handlers

import (
	"io"
	"net/http"
	"strings"

	"github.com/cocofhu/grasp/internal/apperr"
	"github.com/cocofhu/grasp/internal/blob"
	blobhttp "github.com/cocofhu/grasp/internal/blob/httpapi"
	"github.com/cocofhu/grasp/internal/filestore"

	"github.com/gin-gonic/gin"
)

// GetBlob streams a stored attachment by id (blob:{id} without the prefix).
// Image responses sniff magic bytes for Content-Type (no charset) so nosniff
// browsers can decode mislabeled history blobs. Storage bytes/meta are not rewritten.
func (h *Handlers) GetBlob(c *gin.Context) {
	h.serveBlob(c, c.Param("id"), true)
}

func (h *Handlers) serveBlob(c *gin.Context, id string, allowRedirect bool) {
	if h.Blobs == nil {
		writeError(c, apperr.New(http.StatusServiceUnavailable, apperr.BlobStoreUnavailable, "blob store unavailable", nil))
		return
	}
	id = strings.TrimSpace(id)
	ref, err := blob.ParseRef("blob:" + id)
	if err != nil {
		writeError(c, apperr.New(http.StatusBadRequest, apperr.BlobIDInvalid, "invalid blob id", nil))
		return
	}
	rc, meta, err := h.Blobs.Open(c.Request.Context(), ref)
	if err != nil {
		writeError(c, apperr.New(http.StatusNotFound, apperr.AttachmentNotFound, "blob not found", nil))
		return
	}
	defer func() { _ = rc.Close() }()
	blobhttp.Serve(c, rc, meta, func(media string) bool {
		inline := filestore.SafeInlineMedia(media)
		if !allowRedirect || (!inline && c.Query("download") != "1") {
			return false
		}
		return filestore.RedirectDownload(c.Writer, c.Request, func() (string, error) {
			return blob.PresignGet(c.Request.Context(), h.Blobs, ref, filestore.DownloadOptions(meta.Name, media, inline && c.Query("download") != "1"))
		})
	}, writeError)
}

// Called only after the route has checked its existing workspace/share scope.
// Seekable stores stream byte ranges directly so media controls can seek.
func writeAttachmentContent(c *gin.Context, rc io.Reader, meta blob.Meta) {
	blobhttp.Serve(c, rc, meta, nil, writeError)
}
