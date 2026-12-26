// Package address defines browser preview exposure for configured gateways.
package address

import (
	"context"
	"maps"
	"slices"

	"github.com/cocofhu/grasp/plugins/agent-loop/preview/internal/origin"
)

// Name identifies a registered provider.
//
//grasp:enum
type Name string

const (
	Subdomain Name = "subdomain"
	None      Name = "none"
)

const (
	StrategySubdomain = string(Subdomain)
	StrategyNone      = string(None)
)

// Binding records the strategy selected when registering a preview.
type Binding struct {
	Strategy Name
	Key      string
}

// Target keeps the platform mount separate from the application request URI.
type Target struct {
	Mount string
	Entry string
}

// Exposer binds a preview and computes its browser-facing URL.
type Exposer interface {
	Name() string
	Bind(ctx context.Context) (Binding, error)
	URL(ctx context.Context, binding Binding, target Target) string
}

// Inbound is the optional Host matcher. A claimed host stays inside the
// preview trust boundary even when its key is empty or unknown.
type Inbound interface {
	MatchHost(ctx context.Context, authority string) (key string, claimed bool)
}

type Provider func(ctx context.Context, base origin.Base) Exposer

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
