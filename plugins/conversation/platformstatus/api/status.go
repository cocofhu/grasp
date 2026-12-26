// Package api defines the platform status query used by the authenticated shell.
package api

import (
	"context"
	"time"

	ledgerapi "github.com/cocofhu/grasp/plugins/identity/usage/api"
)

type Reader interface {
	PlatformStatus(ctx context.Context, q Query) (Metrics, error)
}

// Query controls the local calendar day used for today's totals.
type Query struct {
	Timezone         string
	UTCOffsetMinutes *int
	Now              time.Time
}

// Metrics keeps unreported token counts null and explicitly reported zeros numeric.
type Metrics struct {
	CumulativeTokens *int64                     `json:"cumulativeTokens"`
	TodayTokens      *int64                     `json:"todayTokens"`
	RunningCount     int64                      `json:"runningCount"`
	AsOf             time.Time                  `json:"asOf"`
	Timezone         string                     `json:"timezone"`
	Accounting       ledgerapi.AccountingStatus `json:"accounting"`
}
