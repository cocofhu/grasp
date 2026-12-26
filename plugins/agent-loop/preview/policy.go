package preview

import (
	"context"

	"github.com/rs/zerolog/log"

	"github.com/cocofhu/grasp/plugins/agent-loop/preview/internal/address"
	"github.com/cocofhu/grasp/plugins/agent-loop/preview/internal/origin"
	"github.com/cocofhu/grasp/plugins/agent-loop/preview/settings"
)

// Policy maps each gateway connection ID to its resolved Exposer.
type Policy struct {
	byConn   map[string]address.Exposer
	inbounds []address.Inbound

	// platformHost is server.public_advertise's hostname; it is never a
	// retired preview ticket host, whatever its first label looks like.
	platformHost string
}

// NewPolicy creates the stateless providers once per canonical origin.
func NewPolicy(opts settings.PolicyOptions) (*Policy, []string, error) {
	connections, warnings, err := settings.Resolve(opts)
	if err != nil {
		return nil, nil, err
	}
	registry := newRegistry()
	ctx := context.Background()
	p := &Policy{
		byConn:       make(map[string]address.Exposer, len(connections)),
		platformHost: origin.PlatformHost(opts.PublicAdvertise),
	}
	byOrigin := make(map[string]address.Exposer)
	for _, conn := range connections {
		ev := log.Info().Str("connection", conn.ConnID).Str("strategy", conn.Strategy)
		switch conn.Strategy {
		case address.StrategyNone:
			p.byConn[conn.ConnID] = registeredExposer(ctx, registry, address.None, origin.Base{})
		case address.StrategySubdomain:
			baseURL := conn.Base.Origin()
			ev = ev.Str("base_url", baseURL)
			exp, exists := byOrigin[baseURL]
			if !exists {
				exp = registeredExposer(ctx, registry, address.Subdomain, conn.Base)
				byOrigin[baseURL] = exp
				p.inbounds = append(p.inbounds, exp.(address.Inbound))
			}
			p.byConn[conn.ConnID] = exp
		}
		ev.Msg("preview address strategy configured")
	}
	return p, warnings, nil
}

func (p *Policy) forConnection(connID string, known bool) address.Exposer {
	if p != nil && known {
		if exp := p.byConn[connID]; exp != nil {
			return exp
		}
	}
	return pathProvider()
}

// retiredTicketHost reports whether authority looks like a preview ticket
// host that no current inbound claims (e.g. a retired base_url still routed
// here by wildcard DNS) and must therefore 404 instead of reaching platform
// routes. The platform's own host is never treated as one, even when its
// first label happens to be 32 hex characters.
func (p *Policy) retiredTicketHost(authority string) bool {
	if !origin.TicketHost(authority) {
		return false
	}
	if p == nil || p.platformHost == "" {
		return true
	}
	host, _ := origin.AuthorityParts(authority)
	return host != p.platformHost
}
