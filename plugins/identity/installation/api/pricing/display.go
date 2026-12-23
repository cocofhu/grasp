package pricing

import (
	"strings"

	"github.com/cocofhu/grasp/plugins/identity/usage/api/tokens"
)

// ResolveUnknownModelDisplayName returns the configured alias or the default display label.
func ResolveUnknownModelDisplayName(alias string) string {
	v := strings.TrimSpace(alias)
	if v == "" || v == tokens.TokenUsageModelUnknown || v == tokens.TokenUsageModelUnknownDisplay {
		return tokens.TokenUsageModelUnknownDisplay
	}
	return v
}

// IsConfiguredUnknownAlias reports whether alias is a real installation override (not empty/default labels).
func IsConfiguredUnknownAlias(alias string) bool {
	v := strings.TrimSpace(alias)
	return v != "" && v != tokens.TokenUsageModelUnknown && v != tokens.TokenUsageModelUnknownDisplay
}
