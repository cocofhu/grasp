package blob

import (
	"context"
	"io"

	"github.com/cocofhu/grasp/internal/filestore/api"
)

// Meta describes a stored blob's presentation metadata.
type Meta struct {
	MimeType string `json:"mimeType"`
	Name     string `json:"name,omitempty"`
	Size     int64  `json:"size"`
	SHA256   string `json:"sha256,omitempty"`
}

// Store persists attachment bytes addressed by Ref.
type Store interface {
	Put(ctx context.Context, r io.Reader, meta Meta) (Ref, error)
	Open(ctx context.Context, ref Ref) (io.ReadCloser, Meta, error)
	Delete(ctx context.Context, ref Ref) error
}

// PresignGet is for attachments whose ownership the caller has already checked.
func PresignGet(ctx context.Context, store Store, ref Ref, options api.DownloadOptions) (string, error) {
	signer, ok := store.(interface {
		PresignGet(context.Context, Ref, api.DownloadOptions) (string, error)
	})
	if !ok {
		return "", nil
	}
	return signer.PresignGet(ctx, ref, options)
}
