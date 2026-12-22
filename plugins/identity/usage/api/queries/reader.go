package queries

import (
	"context"
	"time"

	"gorm.io/gorm"

	"github.com/cocofhu/grasp/plugins/identity/usage/api"
	"github.com/cocofhu/grasp/plugins/identity/usage/internal/app"
	"github.com/cocofhu/grasp/plugins/identity/usage/internal/store/query"
	"github.com/cocofhu/grasp/plugins/storage/database"
)

type reader struct {
	db database.Handle
}

// ReaderFor binds the ledger queries to the application's database.
func ReaderFor(db *gorm.DB) api.Reader {
	return reader{db: database.NewHandle(db)}
}

// SessionReaderFor uses the caller's existing transaction for Conversation usage queries.
func SessionReaderFor(tx *gorm.DB) api.SessionReader {
	return reader{db: database.NewHandle(tx)}
}

func (r reader) Events(ctx context.Context, filter api.EventFilter, cursor api.EventCursor) ([]api.Event, error) {
	return query.Events(ctx, r.db.For(ctx), filter, cursor)
}

func (r reader) Accounting(ctx context.Context, filter api.ReceiptFilter) (api.AccountingStatus, error) {
	db := r.db.For(ctx)
	out := api.AccountingStatus{PendingReports: app.Pending(db)}
	var err error
	out.IncompleteTurns, err = query.CountIncomplete(ctx, db, filter)
	if err == nil {
		out.Incomplete = out.IncompleteTurns > 0 || out.PendingReports > 0
	}
	return out, err
}

func (r reader) PlatformTotals(ctx context.Context, since, through time.Time) (api.Totals, error) {
	return query.PlatformTotals(ctx, r.db.For(ctx), since, through)
}

func (r reader) SourceTotals(ctx context.Context) ([]api.SourceTotal, error) {
	return query.SourceTotals(ctx, r.db.For(ctx))
}

func (r reader) SessionUsage(ctx context.Context, sessionID string) (api.UsageByModel, error) {
	return query.SessionUsage(ctx, r.db.For(ctx), sessionID)
}
