package api

import (
	"context"
	"time"
)

// EventPageSize is the maximum number of events returned for one cursor.
const EventPageSize = 2000

// Writer records usage through the ledger's existing persistence path.
type Writer interface {
	Record(ctx context.Context, entry Entry)
}

type Reader interface {
	ThreadReader
	Events(ctx context.Context, filter EventFilter, cursor EventCursor) ([]Event, error)
	Accounting(ctx context.Context, filter ReceiptFilter) (AccountingStatus, error)
	PlatformTotals(ctx context.Context, since, through time.Time) (Totals, error)
	SourceTotals(ctx context.Context) ([]SourceTotal, error)
}

// ThreadReader reports the model totals and receipt counts for a Solo thread.
type ThreadReader interface {
	ThreadUsage(ctx context.Context, threadID string) (UsageByModel, error)
}

// EventFilter limits an event page by its inclusive start time and sources.
type EventFilter struct {
	Since   *time.Time
	Sources []Source
}

// EventCursor resumes an event scan after a primary key. A zero cursor starts
// at the first event.
type EventCursor struct {
	AfterID uint
}

// ReceiptFilter selects operation receipts. Time bounds are inclusive and
// empty dimensions leave the corresponding filter unset.
type ReceiptFilter struct {
	Since      *time.Time
	Through    *time.Time
	Source     Source
	RunID      string
	WorkflowID string
	NodeType   string
	Phase      Phase
	Status     Status
}

// AccountingStatus describes unavailable and provisional token measurements.
type AccountingStatus struct {
	Incomplete      bool  `json:"incomplete"`
	IncompleteTurns int64 `json:"incompleteTurns"`
	PendingReports  int   `json:"pendingReports"`
}

// Totals gives the row count, cumulative tokens, and tokens in the requested
// time interval.
type Totals struct {
	Reports    int64
	Cumulative int64
	Today      int64
}

type SourceTotal struct {
	Source Source
	Total  int64
}

type ModelBucket struct {
	ModelUsage
	ModelKey string
}

// UsageByModel contains case-sensitive model buckets and the counts of
// reported and incomplete operations for one thread.
type UsageByModel struct {
	Buckets    []ModelBucket
	Reported   int64
	Incomplete int64
}
