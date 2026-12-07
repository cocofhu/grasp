// Package clicatalog lists the models each coding CLI backend can be pinned to.
//
// The CLIs pick a model from ACP_BRIDGE_MODEL, which the sandbox passes on as
// `--model`. None of them can be asked for a catalog without a signed-in
// sandbox, so the pickers read this shipped shortlist instead. It is a
// convenience, never a gate: an id absent from the list still reaches the CLI.
package clicatalog

import "strings"

// Capability tags a model may carry.
const (
	TagVision    = "vision"
	TagReasoning = "reasoning"
	TagFast      = "fast"
)

// Model is one pickable entry. ID is passed to the CLI verbatim.
type Model struct {
	ID     string   `json:"id"`
	Name   string   `json:"name"`
	Vendor string   `json:"vendor"`
	Tags   []string `json:"tags,omitempty"`
	// Aliases are exact saved model IDs still handled by this CLI adapter.
	Aliases []string `json:"aliases,omitempty"`
	// Context is the context window in thousands of tokens; 0 means unknown.
	Context     int  `json:"context,omitempty"`
	Recommended bool `json:"recommended,omitempty"`
	// Efforts lists the reasoning levels the CLI accepts for this model;
	// empty means the CLI exposes none.
	Efforts []string `json:"efforts,omitempty"`
	// DefaultEffort is the level the tool runs the model at when none is
	// chosen; empty means it does not say.
	DefaultEffort string `json:"defaultEffort,omitempty"`
	// ServiceTiers lists the speed tiers beyond standard the CLI accepts for
	// this model, independent of reasoning; empty means standard only.
	ServiceTiers []string `json:"serviceTiers,omitempty"`
}

// CatalogKey names one backend+site list in catalog maps sent to the web, which
// builds the same key (cliCatalogKey) from a group's backend and site. Only
// backends with per-site lists carry the site, so other tools share one list.
func CatalogKey(backend, site string) string {
	id := strings.ToLower(strings.TrimSpace(backend))
	if _, perSite := siteCatalog[id]; perSite {
		if site = strings.TrimSpace(site); site != "" {
			return id + "@" + site
		}
	}
	return id
}

// SiteModels answers the shipped list for one vendor site, and false when the
// backend has no list for that site.
func SiteModels(backend, site string) ([]Model, bool) {
	list, ok := siteCatalog[strings.ToLower(strings.TrimSpace(backend))][strings.TrimSpace(site)]
	if !ok {
		return nil, false
	}
	out := make([]Model, len(list))
	copy(out, list)
	return out, true
}

// ModelsForSite answers the shortlist for a backend on one vendor site. An
// empty or unknown site gets the backend's default list.
func ModelsForSite(backend, site string) []Model {
	if list, ok := SiteModels(backend, site); ok {
		return list
	}
	return Models(backend)
}

// Models answers the shortlist for a backend. Unknown backends, and OpenCode,
// whose models come from the models.dev catalog, get an empty list.
func Models(backend string) []Model {
	list := catalog[strings.ToLower(strings.TrimSpace(backend))]
	out := make([]Model, len(list))
	copy(out, list)
	return out
}
