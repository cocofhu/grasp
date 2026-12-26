package stats

import (
	"context"
	"strings"

	"github.com/cocofhu/grasp/plugins/usage/api"
)

func (s *Service) accounting(ctx context.Context, filter GlobalTokenStatsQuery, window windowSlice) (api.AccountingStatus, error) {
	value := func(raw string) string {
		v := strings.TrimSpace(raw)
		if v == string(GlobalTokenStatsSourceAll) {
			return ""
		}
		return v
	}
	receipts := api.ReceiptFilter{
		Source: api.SourceConversation, SessionID: strings.TrimSpace(filter.SessionID),
		Phase: api.Phase(value(filter.Phase)), Status: api.Status(value(filter.Status)),
	}
	if window.hasStart {
		receipts.Since = &window.start
	}
	if !window.end.IsZero() {
		receipts.Through = &window.end
	}
	return s.Ledger.Accounting(ctx, receipts)
}
