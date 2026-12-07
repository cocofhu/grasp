// Package subdomain serves previews on per-registration wildcard subdomains.
package subdomain

import (
	"context"
	"strings"

	"github.com/cocofhu/grasp/internal/previewexpose/api"
	"github.com/cocofhu/grasp/internal/previewexpose/origin"
)

type exposer struct {
	base origin.Base
}

var (
	_ api.Exposer = (*exposer)(nil)
	_ api.Inbound = (*exposer)(nil)
)

// New builds a subdomain exposer for a validated base origin.
func New(_ context.Context, base origin.Base) api.Exposer {
	return &exposer{base: base}
}

func (s *exposer) Name() string { return api.StrategySubdomain }

func (s *exposer) Bind(ctx context.Context, _ api.Target) (api.Binding, error) {
	if ctx != nil {
		if err := ctx.Err(); err != nil {
			return api.Binding{}, err
		}
	}
	key, err := origin.NewKey()
	if err != nil {
		return api.Binding{}, err
	}
	return api.Binding{Strategy: api.Subdomain, Key: key}, nil
}

func (s *exposer) URL(_ context.Context, _ api.Target, b api.Binding) string {
	if b.Strategy != api.Subdomain || !origin.ValidKey(b.Key) {
		return ""
	}
	return s.base.URL(b.Key)
}

// MatchHost claims requests targeting the base host or any of its subdomains.
// The key is non-empty when the authority has one valid 128-bit hex child label
// and its port matches the configured base port.
func (s *exposer) MatchHost(_ context.Context, authority string) (key string, claimed bool) {
	if !s.base.ContainsHost(authority) {
		return "", false
	}
	host, port := origin.AuthorityParts(authority)
	suffix := "." + s.base.Hostname()
	if !strings.HasSuffix(host, suffix) {
		return "", true
	}
	label := strings.TrimSuffix(host, suffix)
	if !origin.ValidKey(label) || origin.CanonicalPort(s.base.Scheme(), port) != s.base.Port() {
		return "", true
	}
	return label, true
}
