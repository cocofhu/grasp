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

const Local Name = "local"

var ErrClosed = errors.New("file payload store is closed")

// Backend stores payload bytes by SHA-256 digest. Its caller passes validated
// lowercase digests and canonical archive IDs. An empty archive ID selects the
// shared namespace. Close fences writes and archive changes. Published bytes
// remain readable.
type Backend interface {
	Put(ctx context.Context, archiveID string, reader io.Reader, limit int64) (digest string, size int64, err error)
	Open(ctx context.Context, archiveID, digest string) (io.ReadSeekCloser, error)
	PrepareArchive(ctx context.Context, id string) error
	RemoveArchive(ctx context.Context, id string) error
	Close(ctx context.Context)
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
