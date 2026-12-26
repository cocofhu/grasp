package reporting

import (
	"context"
	"sort"
	"strings"
	"time"

	"github.com/cocofhu/grasp/plugins/conversation/api/statstime"
	pricingconfig "github.com/cocofhu/grasp/plugins/identity/installation/api/pricing"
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
	Sort     tokenUsageOrder // time (default) | total | cost
}

// SetSort records the requested order. Unrecognized values keep the default order.
func (q *TokenUsageEventsQuery) SetSort(order string) {
	q.Sort = tokenUsageOrder(order)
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
	rows, err := s.loadLedgerTokenUsageRows(ctx, ledgerRowFilter{since: since})
	if err != nil {
		return TokenUsageEventsResult{}, err
	}
	rows = filterRowsByWindow(rows, plan.cur, loc)

	unknownAlias := pricingconfig.UnknownModelAlias(s.db)
	source := GlobalTokenStatsSource(strings.TrimSpace(string(q.Source)))
	if source == GlobalTokenStatsSourceUnset {
		source = GlobalTokenStatsSourceAll
	}
	modelFilter := strings.TrimSpace(q.ModelKey)
	pricing := LoadTokenPricing(s.db)

	items := make([]TokenUsageEventRow, 0, len(rows))
	for _, row := range rows {
		u, ok := filterGlobalRowUsage(row, q.GlobalTokenStatsQuery, source, modelFilter, unknownAlias)
		if !ok || u.Total() <= 0 {
			continue
		}
		var mk string
		for k := range row.byModel {
			mk = rebucketGlobalModelKey(k, unknownAlias)
		}
		cost, priced := pricing.Cost(mk, u)
		items = append(items, TokenUsageEventRow{
			ID: row.id, At: row.ts.In(loc), Source: string(row.source), Phase: row.phase, Status: string(row.status),
			SessionID: row.sessionID, ModelKey: mk, Total: u.Total(),
			InputTokens: u.InputTokens, OutputTokens: u.OutputTokens,
			CacheReadTokens: u.CacheReadTokens, CacheWriteTokens: u.CacheWriteTokens,
			Cost: cost, Priced: priced,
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
		Currency: pricing.Currency, Items: items[start:end],
	}, nil
}
