package api

import (
	"context"
	"maps"
	"slices"
)

// Name identifies a provider available at composition time.
//
//grasp:enum
type Name string

const Uppercase Name = "uppercase"

type Provider interface {
	Format(ctx context.Context, text string) string
}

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
