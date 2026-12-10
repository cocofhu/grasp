// Package api defines the backing storage for immutable file payloads.
package api

import (
	"context"
	"errors"
	"io"
	"maps"
	"slices"
)

// Name identifies a provider available at composition time.
//
//grasp:enum
type Name string

const (
	Local Name = "local"
	S3    Name = "s3"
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

// DownloadOptions describes the response headers and audience for a signed GET.
type DownloadOptions struct {
	ContentType string
	Disposition string
	Sandbox     bool
}

func (o DownloadOptions) Enabled(web, sandbox bool) bool {
	if o.Sandbox {
		return sandbox
	}
	return web
}

// Presigner is optional. An empty URL preserves the caller's proxy path.
type Presigner interface {
	PresignGet(ctx context.Context, archiveID, digest string, options DownloadOptions) (string, error)
}

// Provider opens a backend for the existing payload root.
type Provider func(ctx context.Context, root string) (Backend, error)

type Registry struct {
	providers map[Name]Provider
}

func (r *Registry) Register(name Name, provider Provider) {
	if r.providers == nil {
		r.providers = make(map[Name]Provider)
	}
	r.providers[name] = provider
}

func (r *Registry) Lookup(name Name) (Provider, bool) {
	provider, ok := r.providers[name]
	return provider, ok
}

func (r *Registry) Names() []Name {
	return slices.Sorted(maps.Keys(r.providers))
}
