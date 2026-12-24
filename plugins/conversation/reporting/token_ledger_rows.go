package reporting

import (
	"context"
	"errors"
	"time"

	ledgerapi "github.com/cocofhu/grasp/plugins/identity/usage/api"
	ledgerqueries "github.com/cocofhu/grasp/plugins/identity/usage/api/queries"
	"github.com/cocofhu/grasp/plugins/identity/usage/api/tokens"
)

// ledgerRowFilter narrows the ledger scan before the reporting filters run.
type ledgerRowFilter struct {
	since *time.Time
}

func ledgerUsage(ev ledgerapi.Event) tokens.TokenUsage {
	return tokens.TokenUsage{
		InputTokens: ev.InputTokens, OutputTokens: ev.OutputTokens,
		CacheReadTokens: ev.CacheReadTokens, CacheWriteTokens: ev.CacheWriteTokens,
	}
}

func ledgerByModel(ev ledgerapi.Event) tokens.TokenUsageByModel {
	key := ev.ModelKey
	if key == "" {
		key = tokens.TokenUsageModelUnknown
	}
	return tokens.TokenUsageByModel{key: {
		InputTokens: ev.InputTokens, OutputTokens: ev.OutputTokens,
		CacheReadTokens: ev.CacheReadTokens, CacheWriteTokens: ev.CacheWriteTokens,
		Source: tokens.ModelTokenUsageSource(ev.ModelSource), Filled: ev.ModelFilled,
	}}
}

// loadLedgerTokenUsageRows maps ledger rows onto the global aggregation shape.
func (s *Service) loadLedgerTokenUsageRows(ctx context.Context, f ledgerRowFilter) ([]globalTokenUsageRow, error) {

	filter := ledgerapi.EventFilter{Since: f.since, Sources: []ledgerapi.Source{ledgerapi.SourceConversation}}
	out := make([]globalTokenUsageRow, 0, 256)
	err := ledgerqueries.ScanEvents(ctx, s.db, filter, func(batch []ledgerapi.Event) {
		for _, ev := range batch {
			out = append(out, globalTokenUsageRow{
				id:        ev.ID,
				ts:        ev.CreatedAt,
				usage:     ledgerUsage(ev),
				byModel:   ledgerByModel(ev),
				sessionID: ev.SessionID,
				source:    tokens.TokenLedgerSourceConversation,
				status:    tokens.TokenLedgerStatus(orDefault(string(ev.Status), string(tokens.TokenLedgerStatusOK))),
				phase:     string(ev.Phase),
			})
		}
	})
	if errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled) {
		return nil, ErrTokenStatsTimeout
	}
	if err != nil {
		return nil, err
	}
	return out, nil
}
