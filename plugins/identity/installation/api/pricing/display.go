package pricing

import (
	"strings"

	"github.com/cocofhu/grasp/plugins/identity/usage/api/tokens"
)

// ResolveUnknownModelDisplayName leaves an unset alias empty for clients to localize.
func ResolveUnknownModelDisplayName(alias string) string {
	v := strings.TrimSpace(alias)
	if v == tokens.TokenUsageModelUnknown {
		return ""
	}
	return v
}

// IsConfiguredUnknownAlias reports whether the installation has a display override.
func IsConfiguredUnknownAlias(alias string) bool {
	return ResolveUnknownModelDisplayName(alias) != ""
}
