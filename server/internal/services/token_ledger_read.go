package services

import (
	"context"
	"errors"
	"time"

	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/tokenledger"
	ledgerapi "github.com/cocofhu/grasp/internal/tokenledger/api"
)

// ledgerRowFilter narrows the ledger scan before the reporting filters run.
type ledgerRowFilter struct {
	since   *time.Time
	sources []string
}

func ledgerUsage(ev ledgerapi.Event) models.TokenUsage {
	return models.TokenUsage{
		InputTokens: ev.InputTokens, OutputTokens: ev.OutputTokens,
		CacheReadTokens: ev.CacheReadTokens, CacheWriteTokens: ev.CacheWriteTokens,
	}
}

func ledgerByModel(ev ledgerapi.Event) models.TokenUsageByModel {
	key := ev.ModelKey
	if key == "" {
		key = models.TokenUsageModelUnknown
	}
	return models.TokenUsageByModel{key: {
		InputTokens: ev.InputTokens, OutputTokens: ev.OutputTokens,
		CacheReadTokens: ev.CacheReadTokens, CacheWriteTokens: ev.CacheWriteTokens,
		Source: models.ModelTokenUsageSource(ev.ModelSource), Filled: ev.ModelFilled,
	}}
}

// ledgerSource classifies a ledger row: every source other than Solo counts as
// workflow usage.
func ledgerSource(source ledgerapi.Source) models.TokenLedgerSource {
	if source == ledgerapi.SourceSolo {
		return models.TokenLedgerSourceSolo
	}
	return models.TokenLedgerSourceWorkflow
}

// loadLedgerTokenUsageRows maps ledger rows onto the global aggregation shape.
func (s *WorkspaceService) loadLedgerTokenUsageRows(ctx context.Context, f ledgerRowFilter) ([]globalTokenUsageRow, error) {
	reader := tokenledger.ReaderFor(s.db)
	filter := ledgerapi.EventFilter{Since: f.since}
	for _, source := range f.sources {
		filter.Sources = append(filter.Sources, ledgerapi.Source(source))
	}
	out := make([]globalTokenUsageRow, 0, 256)
	var cursor ledgerapi.EventCursor
	for {
		batch, err := reader.Events(ctx, filter, cursor)
		if err == nil && len(batch) > 0 {
			err = ctx.Err()
		}
		if errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled) {
			return nil, ErrTokenStatsTimeout
		}
		if err != nil {
			return nil, err
		}
		for _, ev := range batch {
			out = append(out, globalTokenUsageRow{
				id:           ev.ID,
				ts:           ev.CreatedAt,
				usage:        ledgerUsage(ev),
				byModel:      ledgerByModel(ev),
				runID:        ev.RunID,
				runTitle:     ev.RunTitle,
				workflowID:   ev.WorkflowID,
				workflowName: ev.WorkflowName,
				nodeID:       ev.NodeID,
				nodeType:     ev.NodeType,
				threadID:     ev.ThreadID,
				source:       ledgerSource(ev.Source),
				status:       models.TokenLedgerStatus(orDefault(string(ev.Status), string(models.TokenLedgerStatusOK))),
				phase:        string(ev.Phase),
			})
		}
		if len(batch) < ledgerapi.EventPageSize {
			return out, nil
		}
		cursor.AfterID = batch[len(batch)-1].ID
	}
}
