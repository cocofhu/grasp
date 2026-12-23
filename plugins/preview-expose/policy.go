package previewexpose

import (
	"context"

	"github.com/cocofhu/grasp/plugins/preview-expose/api"
	"github.com/cocofhu/grasp/plugins/preview-expose/origin"
	"github.com/cocofhu/grasp/plugins/preview-expose/settings"
)

type ConnSpec = settings.ConnSpec
type PolicyOptions = settings.PolicyOptions

// ConnSummary records the resolved exposure strategy for startup logging.
type ConnSummary struct {
	ConnID   string
	Strategy string
	BaseURL  string
}

// Policy maps each gateway connection ID to its resolved Exposer.
type Policy struct {
	byConn    map[string]api.Exposer
	inbounds  []api.Inbound
	summaries []ConnSummary
	// platformHost is server.public_advertise's hostname; it is never a
	// retired preview ticket host, whatever its first label looks like.
	platformHost string
}

// NewPolicy creates the stateless providers once per canonical origin.
func NewPolicy(opts PolicyOptions) (*Policy, []string, error) {
	connections, warnings, err := settings.Resolve(opts)
	if err != nil {
		return nil, nil, err
	}
	registry := newRegistry()
	ctx := context.Background()
	p := &Policy{
		byConn:       make(map[string]api.Exposer, len(connections)),
		summaries:    make([]ConnSummary, 0, len(connections)),
		platformHost: origin.PlatformHost(opts.PublicAdvertise),
	}
	byOrigin := make(map[string]api.Exposer)
	for _, conn := range connections {
		summary := ConnSummary{ConnID: conn.ConnID, Strategy: conn.Strategy}
		switch conn.Strategy {
		case api.StrategyNone:
			p.byConn[conn.ConnID] = registeredExposer(ctx, registry, api.None, origin.Base{})
		case api.StrategySubdomain:
			summary.BaseURL = conn.Base.Origin()
			exp, exists := byOrigin[summary.BaseURL]
			if !exists {
				exp = registeredExposer(ctx, registry, api.Subdomain, conn.Base)
				byOrigin[summary.BaseURL] = exp
				p.inbounds = append(p.inbounds, exp.(api.Inbound))
			}
			p.byConn[conn.ConnID] = exp
		}
		p.summaries = append(p.summaries, summary)
	}
	return p, warnings, nil
}

// For returns the exposer bound to connID, defaulting to the no-exposure strategy.
func (p *Policy) For(ctx context.Context, connID string, known bool) api.Exposer {
	if p == nil || !known {
		return noneExposer(ctx)
	}
	if exp, ok := p.byConn[connID]; ok && exp != nil {
		return exp
	}
	return noneExposer(ctx)
}

// Inbounds returns the deduplicated list of Inbound handlers across all connections.
func (p *Policy) Inbounds(_ context.Context) []api.Inbound {
	if p == nil || len(p.inbounds) == 0 {
		return nil
	}
	out := make([]api.Inbound, len(p.inbounds))
	copy(out, p.inbounds)
	return out
}

// Summaries returns the resolved strategy summary for each configured connection.
func (p *Policy) Summaries() []ConnSummary {
	if p == nil || len(p.summaries) == 0 {
		return nil
	}
	out := make([]ConnSummary, len(p.summaries))
	copy(out, p.summaries)
	return out
}

// RetiredTicketHost reports whether authority looks like a preview ticket
// host that no current inbound claims (e.g. a retired base_url still routed
// here by wildcard DNS) and must therefore 404 instead of reaching platform
// routes. The platform's own host is never treated as one, even when its
// first label happens to be 32 hex characters.
func (p *Policy) RetiredTicketHost(_ context.Context, authority string) bool {
	if !origin.TicketHost(authority) {
		return false
	}
	if p == nil || p.platformHost == "" {
		return true
	}
	host, _ := origin.AuthorityParts(authority)
	return host != p.platformHost
}
