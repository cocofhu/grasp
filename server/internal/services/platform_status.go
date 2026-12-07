package services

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
func (s *DashboardService) PlatformStatus(ctx context.Context, q PlatformStatusQuery) (PlatformStatusMetrics, error) {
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
	var solos int64
	for _, item := range []struct {
		model any
		where string
		args  []any
		dest  *int64
	}{
		{&models.Run{}, "status = ?", []any{models.RunStatusRunning}, &out.RunningCount},
		{&models.Run{}, "status = ?", []any{models.RunStatusQueued}, &out.QueuedCount},
		// A running Solo only means its environment is alive. Count it as
		// executing only while its chat has an active turn. Starting sessions
		// remain visible because their first turn is still being prepared.
		{&models.SoloSession{}, "status = ? OR (status = ? AND EXISTS (SELECT 1 FROM chat_pending_turns pending WHERE pending.surface = ? AND pending.session_key = solo_sessions.id AND pending.started = ?))",
			[]any{models.SoloStatusStarting, models.SoloStatusRunning, soloPendingSurface, true}, &solos},
	} {
		if err := s.db.WithContext(ctx).Model(item.model).Where(item.where, item.args...).Count(item.dest).Error; err != nil {
			return PlatformStatusMetrics{}, err
		}
	}
	out.RunningCount += solos
	if s.workspace != nil {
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
