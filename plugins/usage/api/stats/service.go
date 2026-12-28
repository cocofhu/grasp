// Package stats builds token analytics and event pages from the usage ledger.
package stats

import (
	"context"
	"errors"

	"github.com/cocofhu/grasp/plugins/usage/api"
	"github.com/cocofhu/grasp/plugins/usage/api/pricing"
)

var ErrUnavailable = errors.New("installation unavailable")

// Ledger keeps a scan on one snapshot even when a report is replaced between pages.
type Ledger interface {
	ScanEvents(context.Context, api.EventFilter, func([]api.Event)) error
	Accounting(context.Context, api.ReceiptFilter) (api.AccountingStatus, error)
}

type Service struct {
	Ledger  Ledger
	Pricing pricing.Settings
}
