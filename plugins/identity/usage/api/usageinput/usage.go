// Package usageinput adapts Agent usage measurements to the ledger contract.
package usageinput

import (
	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/plugins/identity/usage/api"
)

// Measurements preserves absent and explicitly empty usage reports.
func Measurements(usage *models.TokenUsage, byModel models.TokenUsageByModel) (*api.Usage, map[string]api.ModelUsage) {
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
