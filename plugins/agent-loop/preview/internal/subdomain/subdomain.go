// Package subdomain serves previews on per-registration wildcard subdomains.
package subdomain

import (
	"context"
	"strings"

	"github.com/cocofhu/grasp/plugins/agent-loop/preview/internal/address"
	"github.com/cocofhu/grasp/plugins/agent-loop/preview/internal/origin"
)

type exposer struct {
	base origin.Base
}

var (
	_ address.Exposer = (*exposer)(nil)
	_ address.Inbound = (*exposer)(nil)
)

// New builds a subdomain exposer for a validated base origin.
func New(_ context.Context, base origin.Base) address.Exposer {
	return &exposer{base: base}
}

func (s *exposer) Name() string { return address.StrategySubdomain }

func (s *exposer) Bind(ctx context.Context) (address.Binding, error) {
	if ctx != nil {
		if err := ctx.Err(); err != nil {
			return address.Binding{}, err
		}
	}
	key, err := origin.NewKey()
	if err != nil {
		return address.Binding{}, err
	}
	return address.Binding{Strategy: address.Subdomain, Key: key}, nil
}

func (s *exposer) URL(_ context.Context, b address.Binding, target address.Target) string {
	if b.Strategy != address.Subdomain || !origin.ValidKey(b.Key) {
		return ""
	}
	return strings.TrimSuffix(s.base.URL(b.Key), "/") + target.Entry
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
