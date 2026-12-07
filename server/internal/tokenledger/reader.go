package tokenledger

import (
	"context"
	"time"

	"github.com/cocofhu/grasp/internal/tokenledger/api"
	"github.com/cocofhu/grasp/internal/tokenledger/internal/app"
	"github.com/cocofhu/grasp/internal/tokenledger/internal/store/query"
	"gorm.io/gorm"
)

type reader struct {
	db *gorm.DB
}

// ReaderFor binds the ledger queries to the application's database.
func ReaderFor(db *gorm.DB) api.Reader {
	return reader{db: db}
}

// ThreadReaderFor uses the caller's existing transaction for Solo usage queries.
func ThreadReaderFor(tx *gorm.DB) api.ThreadReader {
	return reader{db: tx}
}

func (r reader) Events(ctx context.Context, filter api.EventFilter, cursor api.EventCursor) ([]api.Event, error) {
	return query.Events(ctx, r.db, filter, cursor)
}

func (r reader) Accounting(ctx context.Context, filter api.ReceiptFilter) (api.AccountingStatus, error) {
	out := api.AccountingStatus{PendingReports: app.Pending(r.db)}
	var err error
	out.IncompleteTurns, err = query.CountIncomplete(ctx, r.db, filter)
	if err == nil {
		out.Incomplete = out.IncompleteTurns > 0 || out.PendingReports > 0
	}
	return out, err
}

func (r reader) PlatformTotals(ctx context.Context, since, through time.Time) (api.Totals, error) {
	return query.PlatformTotals(ctx, r.db, since, through)
}

func (r reader) SourceTotals(ctx context.Context) ([]api.SourceTotal, error) {
	return query.SourceTotals(ctx, r.db)
}

func (r reader) ThreadUsage(ctx context.Context, threadID string) (api.UsageByModel, error) {
	return query.ThreadUsage(ctx, r.db, threadID)
}
