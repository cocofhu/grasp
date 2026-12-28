package stats

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/cocofhu/grasp/plugins/usage/api"
	"github.com/cocofhu/grasp/plugins/usage/api/pricing"
	"github.com/cocofhu/grasp/plugins/usage/api/tokens"
)

// A ledger event already describes one model. Resolve its billing key and cost
// once, so event pages and every aggregate use the same measurement.
type pricedEvent struct {
	api.Event
	cost   float64
	priced bool
}

func (s *Service) loadLedgerTokenUsageRows(ctx context.Context, q GlobalTokenStatsQuery, since *time.Time, prices pricing.Table) ([]pricedEvent, error) {
	filter := api.EventFilter{Since: since, Sources: []api.Source{api.SourceConversation}}
	alias := pricing.ResolveUnknownModelDisplayName(s.Pricing.UnknownModelAlias())
	source := GlobalTokenStatsSource(strings.TrimSpace(string(q.Source)))
	status, phase := strings.TrimSpace(q.Status), strings.TrimSpace(q.Phase)
	session, model := strings.TrimSpace(q.SessionID), strings.TrimSpace(q.ModelKey)
	var rows []pricedEvent
	err := s.Ledger.ScanEvents(ctx, filter, func(batch []api.Event) {
		for _, ev := range batch {
			if ev.Status == api.StatusUnset {
				ev.Status = api.StatusOK
			}
			if ev.Total() <= 0 ||
				(source != globalTokenStatsSourceUnset && source != GlobalTokenStatsSourceAll && ev.Source != api.Source(source)) ||
				(status != "" && ev.Status != api.Status(status)) ||
				(phase != "" && orDefault(string(ev.Phase), string(api.PhaseChat)) != phase) ||
				(session != "" && ev.SessionID != session) {
				continue
			}
			raw := ev.ModelKey
			if raw == "" {
				raw = tokens.TokenUsageModelUnknown
			}
			ev.ModelKey = pricing.ModelKey(raw, alias)
			if model != "" && model != raw && model != ev.ModelKey {
				continue
			}
			u := tokens.TokenUsage{
				InputTokens: ev.InputTokens, OutputTokens: ev.OutputTokens,
				CacheReadTokens: ev.CacheReadTokens, CacheWriteTokens: ev.CacheWriteTokens,
			}
			cost, priced := prices.Cost(ev.ModelKey, u)
			rows = append(rows, pricedEvent{Event: ev, cost: cost, priced: priced})
		}
	})
	if errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled) {
		return nil, ErrTokenStatsTimeout
	}
	if err != nil {
		return nil, err
	}
	return rows, nil
}
