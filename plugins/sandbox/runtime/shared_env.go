package runtime

import (
	"strings"

	"github.com/cocofhu/grasp/plugins/agent/credentials/api/envauth"
)

const (
	EnvACPBridgeReasoningEffort = envauth.EnvACPBridgeReasoningEffort
	EnvACPBridgeServiceTier     = envauth.EnvACPBridgeServiceTier
)

const serviceTierStandardEnv = "default"

// ServiceTierEnv encodes a chat speed tier; empty is the standard tier.
func ServiceTierEnv(tier string) string {
	if tier = strings.TrimSpace(tier); tier != "" {
		return tier
	}
	return serviceTierStandardEnv
}

// ParseServiceTierEnv decodes ServiceTierEnv; unset and "default" are standard.
func ParseServiceTierEnv(value string) string {
	if value = strings.TrimSpace(value); value != serviceTierStandardEnv {
		return value
	}
	return ""
}
