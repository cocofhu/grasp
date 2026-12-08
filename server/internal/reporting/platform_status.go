package reporting

import (
	"context"
	"time"

	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/tokenledger"
)

const platformStatusTimeout = 15 * time.Second

// PlatformStatusQuery controls timezone for the local-calendar today window.
type PlatformStatusQuery struct {
	Timezone         string
	UTCOffsetMinutes *int
	Now              time.Time
}

// PlatformStatusMetrics is the sidebar status payload. Null token fields mean
// no usage has been reported; an explicitly reported zero stays zero.
type PlatformStatusMetrics struct {
	CumulativeTokens *int64                `json:"cumulativeTokens"`
	TodayTokens      *int64                `json:"todayTokens"`
	RunningCount     int64                 `json:"runningCount"`
	QueuedCount      int64                 `json:"queuedCount"`
	AsOf             time.Time             `json:"asOf"`
	Timezone         string                `json:"timezone"`
	Accounting       TokenAccountingStatus `json:"accounting"`
}

// PlatformStatus reads both token totals in one SQL snapshot. The cumulative
// path already scans ledger totals, so a conditional today sum avoids the old
// second scan, materialized usage points, and stale process-local day cache.
func (s *Dashboard) PlatformStatus(ctx context.Context, q PlatformStatusQuery) (PlatformStatusMetrics, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	ctx, cancel := context.WithTimeout(ctx, platformStatusTimeout)
	defer cancel()
	loc, label, err := resolveTokenStatsLocation(q.Timezone, q.UTCOffsetMinutes)
	if err != nil {
		return PlatformStatusMetrics{}, err
	}
	now := q.Now
	if now.IsZero() {
		now = time.Now().UTC()
	}
	out := PlatformStatusMetrics{AsOf: now, Timezone: label}
	out.RunningCount, err = s.runs.CountByStatus(ctx, models.RunStatusRunning)
	if err != nil {
		return PlatformStatusMetrics{}, err
	}
	out.QueuedCount, err = s.runs.CountByStatus(ctx, models.RunStatusQueued)
	if err != nil {
		return PlatformStatusMetrics{}, err
	}
	solos, err := s.solo.CountActiveForPlatform(ctx)
	if err != nil {
		return PlatformStatusMetrics{}, err
	}
	out.RunningCount += solos
	if s.includeTokenTotals {
		start := truncateLocalDay(now.In(loc)).UTC()
		totals, err := tokenledger.ReaderFor(s.db).PlatformTotals(ctx, start, now.UTC())
		if err != nil {
			return PlatformStatusMetrics{}, err
		}
		if totals.Reports > 0 {
			out.CumulativeTokens = &totals.Cumulative
			out.TodayTokens = &totals.Today
		}
	}
	out.Accounting, err = loadTokenAccountingStatus(ctx, s.db, GlobalTokenStatsQuery{}, windowSlice{end: now.In(loc)})
	return out, err
}
