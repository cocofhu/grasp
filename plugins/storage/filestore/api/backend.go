// Package api defines the backing storage for immutable file payloads.
package api

import (
	"context"
	"errors"
	"io"
)

var ErrClosed = errors.New("file payload store is closed")

// ObjectKey identifies a published object by archive and SHA-256 digest.
type ObjectKey struct {
	ArchiveID string
	Digest    string
}

type archiveContextKey struct{}

// WithArchive scopes writes to a validated archive ID. An empty ID selects
// the shared namespace, overriding any archive already in ctx.
func WithArchive(ctx context.Context, id string) context.Context {
	return context.WithValue(ctx, archiveContextKey{}, id)
}

// ArchiveID returns the active archive ID, or empty for the shared namespace.
func ArchiveID(ctx context.Context) string {
	id, _ := ctx.Value(archiveContextKey{}).(string)
	return id
}

// Backend stores payload bytes by SHA-256 digest. Its caller passes validated
// lowercase digests and canonical archive IDs. An empty archive ID selects the
// shared namespace. Close fences writes and archive changes. Published bytes
// remain readable.
type Backend interface {
	// Put resolves the archive from ctx once the payload is ready to publish.
	Put(ctx context.Context, reader io.Reader, limit int64) (ObjectKey, int64, error)
	Open(ctx context.Context, archiveID, digest string) (io.ReadSeekCloser, error)
	PrepareArchive(ctx context.Context, id string) error
	RemoveArchive(ctx context.Context, id string) error
	Close(ctx context.Context)
}
