// Package usageinput defines how Agent operations report token measurements.
package usageinput

import (
	"github.com/cocofhu/grasp/plugins/identity/usage/api"
	"github.com/cocofhu/grasp/plugins/identity/usage/api/tokens"
)

// Measurements preserves absent and explicitly empty usage reports.
func Measurements(usage *tokens.TokenUsage, byModel tokens.TokenUsageByModel) (*api.Usage, map[string]api.ModelUsage) {
	if byModel == nil {
		return (*api.Usage)(usage), nil
	}
	buckets := make(map[string]api.ModelUsage, len(byModel))
	for key, value := range byModel {
		buckets[key] = api.ModelUsage{
			InputTokens: value.InputTokens, OutputTokens: value.OutputTokens,
			CacheReadTokens: value.CacheReadTokens, CacheWriteTokens: value.CacheWriteTokens,
			Source: api.ModelSource(value.Source), Filled: value.Filled,
		}
	}
	return (*api.Usage)(usage), buckets
}
