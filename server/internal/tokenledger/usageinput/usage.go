// Package usageinput adapts Agent usage measurements to the ledger contract.
package usageinput

import (
	"context"
	"time"

	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/tokenledger/api"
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

// StatusFromNode maps a StateRun or node outcome status to a ledger status.
func StatusFromNode(status models.NodeRunStatus) api.Status {
	switch status {
	case models.NodeRunStatusFailed:
		return api.StatusFailed
	case models.NodeRunStatusCancelled:
		return api.StatusCancelled
	default:
		return api.StatusOK
	}
}

// RecordWorkflow submits a workflow usage delta independently of request cancellation.
func RecordWorkflow(ledger api.Writer, entry api.Entry, usage *models.TokenUsage, byModel models.TokenUsageByModel) {
	if ledger == nil {
		return
	}
	entry.Source = api.SourceWorkflow
	if entry.At.IsZero() {
		entry.At = time.Now()
	}
	entry.Usage, entry.ByModel = Measurements(usage, byModel)
	ledger.Record(context.Background(), entry)
}
