package reporting

import (
	"context"
	"strings"

	"github.com/cocofhu/grasp/internal/tokenledger"
	ledgerapi "github.com/cocofhu/grasp/internal/tokenledger/api"
	"gorm.io/gorm"
)

// TokenAccountingStatus makes unavailable or provisional measurements explicit.
// Counts cover receipts created since this accounting version was installed;
// report completeness is tracked separately from token totals.
type TokenAccountingStatus struct {
	Incomplete      bool  `json:"incomplete"`
	IncompleteTurns int64 `json:"incompleteTurns"`
	PendingReports  int   `json:"pendingReports"`
}

func loadTokenAccountingStatus(ctx context.Context, db *gorm.DB, filter GlobalTokenStatsQuery, window windowSlice) (TokenAccountingStatus, error) {
	value := func(raw string) string {
		v := strings.TrimSpace(raw)
		if v == string(GlobalTokenStatsSourceAll) {
			return ""
		}
		return v
	}
	receipts := ledgerapi.ReceiptFilter{
		Source: ledgerapi.Source(value(string(filter.Source))),
		RunID:  value(filter.RunID), WorkflowID: value(filter.WorkflowID), NodeType: value(filter.NodeType),
		Phase: ledgerapi.Phase(value(filter.Phase)), Status: ledgerapi.Status(value(filter.Status)),
	}
	if window.hasStart {
		receipts.Since = &window.start
	}
	if !window.end.IsZero() {
		receipts.Through = &window.end
	}
	out, err := tokenledger.ReaderFor(db).Accounting(ctx, receipts)
	return TokenAccountingStatus(out), err
}
