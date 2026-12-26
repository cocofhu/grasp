// Package platformstatus reads current conversation activity and token totals.
package platformstatus

import (
	"context"
	"time"

	"github.com/cocofhu/grasp/plugins/conversation/api/statstime"
	"github.com/cocofhu/grasp/plugins/conversation/platformstatus/api"
	ledgerapi "github.com/cocofhu/grasp/plugins/identity/usage/api"
)

const platformStatusTimeout = 15 * time.Second

type Ledger interface {
	PlatformTotals(ctx context.Context, since, through time.Time) (ledgerapi.Totals, error)
	Accounting(ctx context.Context, filter ledgerapi.ReceiptFilter) (ledgerapi.AccountingStatus, error)
}

type Service struct {
	ledger      Ledger
	countActive func(context.Context) (int64, error)
}

func New(ledger Ledger, countActive func(context.Context) (int64, error)) *Service {
	return &Service{ledger: ledger, countActive: countActive}
}

// PlatformStatus reads both token totals in one SQL snapshot.
func (s *Service) PlatformStatus(ctx context.Context, q api.Query) (api.Metrics, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	ctx, cancel := context.WithTimeout(ctx, platformStatusTimeout)
	defer cancel()
	loc, label, err := statstime.Location(q.Timezone, q.UTCOffsetMinutes)
	if err != nil {
		return api.Metrics{}, err
	}
	now := q.Now
	if now.IsZero() {
		now = time.Now().UTC()
	}
	running, err := s.countActive(ctx)
	if err != nil {
		return api.Metrics{}, err
	}
	local := now.In(loc)
	totals, err := s.ledger.PlatformTotals(ctx, statstime.StartOfDay(local).UTC(), now.UTC())
	if err != nil {
		return api.Metrics{}, err
	}
	out := api.Metrics{AsOf: now, Timezone: label, RunningCount: running}
	if totals.Reports > 0 {
		out.CumulativeTokens = &totals.Cumulative
		out.TodayTokens = &totals.Today
	}
	out.Accounting, err = s.ledger.Accounting(ctx, ledgerapi.ReceiptFilter{
		Source: ledgerapi.SourceConversation, Through: &local,
	})
	return out, err
}
