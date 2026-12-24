package settings

import (
	"fmt"
	"strings"

	"github.com/cocofhu/grasp/plugins/preview-expose/api"
	"github.com/cocofhu/grasp/plugins/preview-expose/origin"
)

const (
	StrategyAuto      = "auto"
	StrategySubdomain = api.StrategySubdomain
	StrategyNone      = api.StrategyNone
)

// ConnSpec describes one gateway connection's preview exposure inputs.
type ConnSpec struct {
	ConnID   string // sandbox.runners[].id
	Strategy string // Connection-level preview_expose.strategy ("" inherits global)
	BaseURL  string // Connection-level preview_expose.subdomain.base_url ("" inherits global)
}

// PolicyOptions configures a Policy across all gateway connections.
type PolicyOptions struct {
	GlobalStrategy  string // "" | "auto" | "subdomain" | "none"
	GlobalBaseURL   string
	PublicAdvertise string
	Production      bool
	Connections     []ConnSpec
}

// Resolved describes the canonical, validated origin for one Runner. A zero
// Base indicates that no standalone exposure was selected.
type Resolved struct {
	ConnID   string
	Strategy string
	Base     origin.Base
}

// Resolve validates the effective strategies without constructing providers.
// The loader rejects invalid snapshots before publishing them on reload.
func Resolve(opts PolicyOptions) ([]Resolved, []string, error) {
	globalStrategy := strings.ToLower(strings.TrimSpace(opts.GlobalStrategy))
	if globalStrategy == "" {
		globalStrategy = StrategyAuto
	}
	switch globalStrategy {
	case StrategyAuto, StrategySubdomain, StrategyNone:
	default:
		return nil, nil, fmt.Errorf("invalid preview.expose.strategy %q (must be auto, subdomain, or none)", opts.GlobalStrategy)
	}
	globalBase := strings.TrimSpace(opts.GlobalBaseURL)

	var bases []origin.Base
	var warnings []string
	origins := make(map[string]bool)
	result := make([]Resolved, 0, len(opts.Connections))
	for _, conn := range opts.Connections {
		label := conn.ConnID
		effective, baseRaw, err := resolveStrategy(conn, globalStrategy, globalBase)
		if err != nil {
			return nil, nil, err
		}
		resolved := Resolved{ConnID: label, Strategy: effective}
		if effective == StrategySubdomain {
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
			if !origins[baseOrigin] {
				if warn != "" {
					warnings = append(warnings, warn)
				}
				if err := checkBaseOverlap(label, base, bases); err != nil {
					return nil, nil, err
				}
				origins[baseOrigin] = true
				bases = append(bases, base)
			}
			resolved.Base = base
		}
		result = append(result, resolved)
	}
	return result, warnings, nil
}

func checkBaseOverlap(label string, base origin.Base, bases []origin.Base) error {
	for _, prev := range bases {
		if prev.Overlaps(base) {
			return fmt.Errorf("gateway %q: preview subdomain base_url %q overlaps with %q", label, base.Origin(), prev.Origin())
		}
	}
	return nil
}

func resolveStrategy(conn ConnSpec, globalStrategy, globalBase string) (string, string, error) {
	rawStrategy := strings.ToLower(strings.TrimSpace(conn.Strategy))
	if rawStrategy == "" || rawStrategy == StrategyAuto {
		rawStrategy = globalStrategy
	}
	switch rawStrategy {
	case StrategyAuto, StrategySubdomain, StrategyNone:
	default:
		return "", "", fmt.Errorf("gateway %q: invalid preview_expose.strategy %q", conn.ConnID, conn.Strategy)
	}

	baseRaw := strings.TrimSpace(conn.BaseURL)
	if baseRaw == "" {
		baseRaw = globalBase
	}
	effective := rawStrategy
	if effective == StrategyAuto {
		effective = StrategyNone
		if baseRaw != "" {
			effective = StrategySubdomain
		}
	}
	return effective, baseRaw, nil
}
