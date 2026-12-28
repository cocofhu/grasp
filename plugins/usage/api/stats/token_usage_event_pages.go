package stats

import (
	"context"
	"sort"
	"time"

	"github.com/cocofhu/grasp/plugins/usage/api/pricing"
	"github.com/cocofhu/grasp/plugins/usage/api/statstime"
)

const (
	tokenEventsDefaultPageSize = 50
	tokenEventsMaxPageSize     = 200
)

// TokenUsageEventsQuery pages ledger rows under the same filters as GlobalTokenStats.
type TokenUsageEventsQuery struct {
	GlobalTokenStatsQuery
	Page     int
	PageSize int
	Sort     TokenUsageOrder // time (default) | total | cost
}

// TokenUsageEventRow is one ledger row as shown in the drill-down list.
type TokenUsageEventRow struct {
	ID               uint      `json:"id"`
	At               time.Time `json:"at"`
	Source           string    `json:"source"`
	Phase            string    `json:"phase,omitempty"`
	Status           string    `json:"status"`
	SessionID        string    `json:"sessionId,omitempty"`
	ModelKey         string    `json:"modelKey"`
	Total            int64     `json:"total"`
	InputTokens      int64     `json:"inputTokens"`
	OutputTokens     int64     `json:"outputTokens"`
	CacheReadTokens  int64     `json:"cacheReadTokens"`
	CacheWriteTokens int64     `json:"cacheWriteTokens"`
	Cost             float64   `json:"cost"`
	Priced           bool      `json:"priced"`
}

// TokenUsageEventsResult is GET /api/stats/token/events payload.
type TokenUsageEventsResult struct {
	Total    int                  `json:"total"`
	Page     int                  `json:"page"`
	PageSize int                  `json:"pageSize"`
	Currency string               `json:"currency"`
	Items    []TokenUsageEventRow `json:"items"`
}

// TokenUsageEvents lists ledger rows in the current window under the stats filters.
func (s *Service) TokenUsageEvents(ctx context.Context, q TokenUsageEventsQuery) (TokenUsageEventsResult, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	ctx, cancel := context.WithTimeout(ctx, tokenStatsTimeout)
	defer cancel()

	loc, _, err := statstime.Location(q.Timezone, q.UTCOffsetMinutes)
	if err != nil {
		return TokenUsageEventsResult{}, err
	}
	now := q.Now
	if now.IsZero() {
		now = time.Now().UTC()
	}
	plan, err := resolveGlobalWindow(q.GlobalTokenStatsQuery, now.In(loc))
	if err != nil {
		return TokenUsageEventsResult{}, err
	}
	var since *time.Time
	if plan.cur.hasStart {
		t := plan.cur.start
		since = &t
	}
	prices := pricing.Load(s.Pricing)
	rows, err := s.loadLedgerTokenUsageRows(ctx, q.GlobalTokenStatsQuery, since, prices)
	if err != nil {
		return TokenUsageEventsResult{}, err
	}
	rows = filterRowsByWindow(rows, plan.cur, loc)

	items := make([]TokenUsageEventRow, 0, len(rows))
	for _, row := range rows {
		items = append(items, TokenUsageEventRow{
			ID: row.ID, At: row.CreatedAt.In(loc), Source: string(row.Source), Phase: string(row.Phase), Status: string(row.Status),
			SessionID: row.SessionID, ModelKey: row.ModelKey, Total: row.Total(),
			InputTokens: row.InputTokens, OutputTokens: row.OutputTokens,
			CacheReadTokens: row.CacheReadTokens, CacheWriteTokens: row.CacheWriteTokens,
			Cost: row.cost, Priced: row.priced,
		})
	}

	switch q.Sort {
	case tokenUsageOrderTotal:
		sort.SliceStable(items, func(i, j int) bool { return items[i].Total > items[j].Total })
	case tokenUsageOrderCost:
		sort.SliceStable(items, func(i, j int) bool { return items[i].Cost > items[j].Cost })
	default:
		sort.SliceStable(items, func(i, j int) bool {
			if !items[i].At.Equal(items[j].At) {
				return items[i].At.After(items[j].At)
			}
			return items[i].ID > items[j].ID
		})
	}

	size := q.PageSize
	if size <= 0 {
		size = tokenEventsDefaultPageSize
	}
	if size > tokenEventsMaxPageSize {
		size = tokenEventsMaxPageSize
	}
	page := q.Page
	if page < 1 {
		page = 1
	}
	start := len(items)
	if page-1 <= len(items)/size {
		start = (page - 1) * size
	}
	end := start + size
	if end > len(items) {
		end = len(items)
	}
	return TokenUsageEventsResult{
		Total: len(items), Page: page, PageSize: size,
		Currency: prices.Currency, Items: items[start:end],
	}, nil
}
