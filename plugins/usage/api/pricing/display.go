package pricing

import (
	"strings"

	"github.com/cocofhu/grasp/plugins/usage/api/tokens"
)

// ResolveUnknownModelDisplayName leaves an unset alias empty for clients to localize.
func ResolveUnknownModelDisplayName(alias string) string {
	v := strings.TrimSpace(alias)
	if v == tokens.TokenUsageModelUnknown {
		return ""
	}
	return v
}

// ModelKey merges unattributed usage into the configured default model for billing.
func ModelKey(key, alias string) string {
	if key == tokens.TokenUsageModelUnknown && alias != "" {
		return alias
	}
	return key
}
