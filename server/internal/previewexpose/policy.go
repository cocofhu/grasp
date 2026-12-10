package previewexpose

import (
	"context"
	"fmt"
	"strings"

	"github.com/cocofhu/grasp/internal/previewexpose/api"
	"github.com/cocofhu/grasp/internal/previewexpose/origin"
)

// ConnSpec describes one gateway connection's preview exposure inputs.
type ConnSpec struct {
	ConnID    string           // "" for legacy/primary gateway, otherwise sandbox.gateways[].id
	Transport GatewayTransport // "direct" or "gateway"
	Strategy  string           // Connection-level preview_expose.strategy ("" inherits global)
	BaseURL   string           // Connection-level preview_expose.subdomain.base_url ("" inherits global)
}

// PolicyOptions configures a Policy across all gateway connections.
type PolicyOptions struct {
	GlobalStrategy   string // "" | "auto" | "subdomain" | "none" ("direct" forbidden globally)
	GlobalBaseURL    string
	PrivateEndpoints bool // User-explicit sandbox.private_endpoints (affects auto only)
	PublicAdvertise  string
	Production       bool
	Connections      []ConnSpec
}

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

// LegacyGatewayID is reserved for the primary gateway without a configured ID.
const LegacyGatewayID = "legacy"

// NewPolicy validates and resolves effective preview exposure strategies per connection.
func NewPolicy(opts PolicyOptions) (*Policy, []string, error) {
	globalStrategy := strings.ToLower(strings.TrimSpace(opts.GlobalStrategy))
	if globalStrategy == "" {
		globalStrategy = StrategyAuto
	}
	switch globalStrategy {
	case StrategyAuto, StrategySubdomain, StrategyNone:
	case StrategyDirect:
		return nil, nil, fmt.Errorf("preview.expose.strategy cannot be %q globally; configure it per direct gateway connection instead", StrategyDirect)
	default:
		return nil, nil, fmt.Errorf("invalid preview.expose.strategy %q (must be auto, subdomain, or none)", opts.GlobalStrategy)
	}
	globalBase := strings.TrimSpace(opts.GlobalBaseURL)

	registry := newRegistry()
	ctx := context.Background()
	p := &Policy{
		byConn:       make(map[string]api.Exposer, len(opts.Connections)),
		summaries:    make([]ConnSummary, 0, len(opts.Connections)),
		platformHost: origin.PlatformHost(opts.PublicAdvertise),
	}
	byOrigin := make(map[string]api.Exposer)
	var bases []origin.Base
	var warnings []string
	warnedOrigins := make(map[string]bool)

	for _, conn := range opts.Connections {
		label := conn.ConnID
		if label == "" {
			label = LegacyGatewayID
		}
		transport := GatewayTransport(strings.ToLower(strings.TrimSpace(string(conn.Transport))))
		if transport == TransportUnset {
			transport = TransportDirect
		}
		rawStrategy := strings.ToLower(strings.TrimSpace(conn.Strategy))
		if rawStrategy == "" || rawStrategy == StrategyAuto {
			rawStrategy = globalStrategy
		}
		switch rawStrategy {
		case StrategyAuto, StrategyDirect, StrategySubdomain, StrategyNone:
		default:
			return nil, nil, fmt.Errorf("gateway %q: invalid preview_expose.strategy %q", label, conn.Strategy)
		}

		baseRaw := strings.TrimSpace(conn.BaseURL)
		if baseRaw == "" {
			baseRaw = globalBase
		}
		private := transport == TransportGateway || opts.PrivateEndpoints

		effective := rawStrategy
		if effective == StrategyAuto {
			switch {
			case private && baseRaw != "":
				effective = StrategySubdomain
			case private:
				effective = StrategyNone
			default:
				effective = StrategyDirect
			}
		}

		switch effective {
		case StrategyDirect:
			if transport == TransportGateway {
				return nil, nil, fmt.Errorf("gateway %q: preview_expose.strategy %q is not allowed on gateway transport", label, StrategyDirect)
			}
			p.byConn[conn.ConnID] = registeredExposer(ctx, registry, api.Direct, origin.Base{})
			p.summaries = append(p.summaries, ConnSummary{ConnID: conn.ConnID, Strategy: StrategyDirect})
		case StrategyNone:
			p.byConn[conn.ConnID] = registeredExposer(ctx, registry, api.None, origin.Base{})
			p.summaries = append(p.summaries, ConnSummary{ConnID: conn.ConnID, Strategy: StrategyNone})
		case StrategySubdomain:
			if baseRaw == "" {
				return nil, nil, fmt.Errorf("gateway %q: preview_expose.strategy %q requires subdomain.base_url", label, StrategySubdomain)
			}
			base, err := origin.ParseBase(baseRaw)
			if err != nil {
				return nil, nil, fmt.Errorf("gateway %q: %w", label, err)
			}
			warn, err := base.ValidatePlatformOrigin(opts.PublicAdvertise, opts.Production)
			if err != nil {
				return nil, nil, fmt.Errorf("gateway %q: %w", label, err)
			}
			baseOrigin := base.Origin()
			if warn != "" && !warnedOrigins[baseOrigin] {
				warnedOrigins[baseOrigin] = true
				warnings = append(warnings, warn)
			}
			exp, exists := byOrigin[baseOrigin]
			if !exists {
				for _, prev := range bases {
					if prev.Overlaps(base) {
						return nil, nil, fmt.Errorf("gateway %q: preview subdomain base_url %q overlaps with %q", label, baseOrigin, prev.Origin())
					}
				}
				exp = registeredExposer(ctx, registry, api.Subdomain, base)
				byOrigin[baseOrigin] = exp
				bases = append(bases, base)
				p.inbounds = append(p.inbounds, exp.(api.Inbound))
			}
			p.byConn[conn.ConnID] = exp
			p.summaries = append(p.summaries, ConnSummary{ConnID: conn.ConnID, Strategy: StrategySubdomain, BaseURL: baseOrigin})
		}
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
