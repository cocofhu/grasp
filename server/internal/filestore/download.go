package filestore

import (
	"context"
	"io"
	"mime"
	"net/http"
	"path/filepath"
	"strings"

	"github.com/cocofhu/grasp/internal/filestore/api"
)

type signedReader struct {
	io.ReadSeekCloser
	signer  api.Presigner
	archive string
	digest  string
}

func (r signedReader) presignGet(ctx context.Context, options api.DownloadOptions) (string, error) {
	return r.signer.PresignGet(ctx, r.archive, r.digest, options)
}

// PresignReader uses the capability carried by a reader that the caller has
// already opened after authorizing access to its owning record.
func PresignReader(ctx context.Context, reader io.Reader, options api.DownloadOptions) (string, error) {
	if source, ok := reader.(signedReader); ok {
		return source.presignGet(ctx, options)
	}
	return "", nil
}

// SafeInlineMedia allows the static formats suitable for an object-store
// response, which cannot carry the application's content security policy.
func SafeInlineMedia(contentType string) bool {
	media, _, err := mime.ParseMediaType(contentType)
	if err != nil {
		return false
	}
	switch media {
	case "image/png", "image/jpeg", "image/gif", "image/webp", "image/avif":
		return true
	}
	return strings.HasPrefix(media, "audio/") || strings.HasPrefix(media, "video/")
}

func DownloadOptions(name, media string, inline bool) api.DownloadOptions {
	disposition := "attachment"
	if inline {
		disposition = "inline"
	} else {
		media = "application/octet-stream"
	}
	name = filepath.Base(strings.ReplaceAll(name, "\\", "/"))
	return api.DownloadOptions{
		ContentType: media,
		Disposition: mime.FormatMediaType(disposition, map[string]string{"filename": name}),
	}
}

// RedirectDownload keeps programmatic browser fetches on the same origin and
// lets ServeContent handle HEAD and multiple ranges, which a signed GET cannot.
func RedirectDownload(w http.ResponseWriter, r *http.Request, sign func() (string, error)) bool {
	const (
		fetchModeCORS       = "cors"
		fetchModeSameOrigin = "same-origin"
	)
	mode := r.Header.Get("Sec-Fetch-Mode")
	if r.Method != http.MethodGet || mode == fetchModeCORS || mode == fetchModeSameOrigin || strings.Contains(r.Header.Get("Range"), ",") {
		return false
	}
	url, err := sign()
	if err != nil || url == "" {
		return false
	}
	w.Header().Set("Location", url)
	w.Header().Set("Cache-Control", "private, no-store")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.WriteHeader(http.StatusFound)
	return true
}
