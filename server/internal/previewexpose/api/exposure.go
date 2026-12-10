// Package api defines browser preview exposure for configured gateways.
package api

import (
	"context"
	"maps"
	"slices"

	"github.com/cocofhu/grasp/internal/previewexpose/origin"
)

// Name identifies a registered provider.
//
//grasp:enum
type Name string

const (
	Unset     Name = ""
	Direct    Name = "direct"
	Subdomain Name = "subdomain"
	None      Name = "none"
)

const (
	StrategyDirect    = string(Direct)
	StrategySubdomain = string(Subdomain)
	StrategyNone      = string(None)
)

// Target describes a registered preview's upstream sandbox endpoint.
type Target struct {
	Upstream string
}

// Binding describes a registration’s exposure fields. Legacy registrations
// can carry the Unset strategy.
type Binding struct {
	Strategy Name
	Key      string
}

// Exposer binds a preview and computes its browser-facing URL.
type Exposer interface {
	Name() string
	Bind(ctx context.Context, target Target) (Binding, error)
	URL(ctx context.Context, target Target, binding Binding) string
}

// Inbound is the optional Host matcher. A claimed host stays inside the
// preview trust boundary even when its key is empty or unknown.
type Inbound interface {
	MatchHost(ctx context.Context, authority string) (key string, claimed bool)
}

// Selector exposes the configured policy's read side to callers.
type Selector interface {
	For(ctx context.Context, connID string, known bool) Exposer
	Inbounds(ctx context.Context) []Inbound
	RetiredTicketHost(ctx context.Context, authority string) bool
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
