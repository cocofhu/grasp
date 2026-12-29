package query

import (
	"context"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	config "github.com/cocofhu/grasp/plugins/storage/settings"
	"github.com/cocofhu/grasp/plugins/usage/api"
	"github.com/cocofhu/grasp/plugins/usage/internal/store"
)

const totalSQL = "input_tokens + output_tokens + cache_read_tokens + cache_write_tokens"

func Events(ctx context.Context, db *gorm.DB, filter api.EventFilter, cursor api.EventCursor) ([]api.Event, error) {
	q := db.WithContext(ctx).Model(&store.TokenUsageEvent{})
	if filter.Since != nil {
		q = q.Where("created_at >= ?", filter.Since.UTC())
	}
	if len(filter.Sources) > 0 {
		q = q.Where("source IN ?", filter.Sources)
	}
	id := clause.Column{Table: clause.CurrentTable, Name: clause.PrimaryKey}
	if cursor.AfterID != 0 {
		q = q.Where(clause.Gt{Column: id, Value: cursor.AfterID})
	}
	var batch []store.TokenUsageEvent
	if err := q.Order(clause.OrderByColumn{Column: id}).Limit(api.EventPageSize).Find(&batch).Error; err != nil {
		return nil, err
	}
	out := make([]api.Event, 0, len(batch))
	for _, event := range batch {
		out = append(out, api.Event{
			ID: event.ID, ReportID: event.ReportID, CreatedAt: event.CreatedAt,
			Source: api.Source(event.Source), Phase: api.Phase(event.Phase), Status: api.Status(event.Status),
			SessionID: event.SessionID, SandboxID: event.SandboxID,
			ModelKey: event.ModelKey, ModelSource: api.ModelSource(event.ModelSource), ModelFilled: event.ModelFilled,
			InputTokens: event.InputTokens, OutputTokens: event.OutputTokens,
			CacheReadTokens: event.CacheReadTokens, CacheWriteTokens: event.CacheWriteTokens,
		})
	}
	return out, nil
}

func CountIncomplete(ctx context.Context, db *gorm.DB, filter api.ReceiptFilter) (int64, error) {
	q := db.WithContext(ctx).Model(&store.TokenUsageReport{})
	if filter.Since != nil {
		q = q.Where("created_at >= ?", filter.Since.UTC())
	}
	if filter.Through != nil {
		q = q.Where("created_at <= ?", filter.Through.UTC())
	}
	for _, field := range []struct{ key, value string }{
		{"source", string(filter.Source)}, {"session_id", filter.SessionID},
		{"phase", string(filter.Phase)}, {"status", string(filter.Status)},
	} {
		if field.value != "" {
			q = q.Where(field.key+" = ?", field.value)
		}
	}
	var count int64
	err := q.Where("(reported = ? OR partial = ?)", false, true).Count(&count).Error
	return count, err
}

func PlatformTotals(ctx context.Context, db *gorm.DB, since, through time.Time) (api.Totals, error) {
	var totals api.Totals
	err := db.WithContext(ctx).Model(&store.TokenUsageEvent{}).Select(
		"COUNT(*) AS reports, COALESCE(SUM("+totalSQL+"), 0) AS cumulative, "+
			"COALESCE(SUM(CASE WHEN created_at >= ? AND created_at <= ? THEN "+totalSQL+" ELSE 0 END), 0) AS today",
		since.UTC(), through.UTC()).Scan(&totals).Error
	return totals, err
}

func SourceTotals(ctx context.Context, db *gorm.DB) ([]api.SourceTotal, error) {
	var totals []api.SourceTotal
	err := db.WithContext(ctx).Model(&store.TokenUsageEvent{}).
		Select("source, SUM(" + totalSQL + ") AS total").Group("source").Scan(&totals).Error
	return totals, err
}

func SessionUsage(ctx context.Context, db *gorm.DB, sessionID string) (api.UsageByModel, error) {
	return conversationUsage(db.WithContext(ctx).Where("source = ? AND session_id = ?", api.SourceConversation, sessionID))
}

// ProjectUsage aggregates authorized session IDs without a round trip per chat.
func ProjectUsage(ctx context.Context, db *gorm.DB, sessionIDs clause.Expression) (api.UsageByModel, error) {
	return conversationUsage(db.WithContext(ctx).Where("source = ? AND session_id IN ?", api.SourceConversation, sessionIDs))
}

func conversationUsage(scope *gorm.DB) (api.UsageByModel, error) {
	var buckets []api.ModelBucket
	// Group by the exact key even when the database uses a case-insensitive collation.
	modelKeyGroup := "HEX(model_key)"
	if scope.Dialector.Name() == string(config.DatabaseDriverPostgres) {
		modelKeyGroup = `model_key COLLATE "C"`
	}
	if err := scope.Session(&gorm.Session{}).Model(&store.TokenUsageEvent{}).
		Select(`COALESCE(MIN(model_key), '') AS model_key,
		        COALESCE(SUM(input_tokens), 0) AS input_tokens,
		        COALESCE(SUM(output_tokens), 0) AS output_tokens,
		        COALESCE(SUM(cache_read_tokens), 0) AS cache_read_tokens,
		        COALESCE(SUM(cache_write_tokens), 0) AS cache_write_tokens,
		        MAX(CASE WHEN model_filled = ? OR model_source = ? THEN 1 ELSE 0 END) AS filled`,
			true, api.ModelSourceBridge).
		Group(modelKeyGroup).Scan(&buckets).Error; err != nil {
		return api.UsageByModel{}, err
	}
	var reports struct {
		Reported   int64
		Incomplete int64
	}
	if err := scope.Session(&gorm.Session{}).Model(&store.TokenUsageReport{}).
		Select(`COALESCE(SUM(CASE WHEN reported = ? THEN 1 ELSE 0 END), 0) AS reported,
		        COALESCE(SUM(CASE WHEN reported = ? OR partial = ? THEN 1 ELSE 0 END), 0) AS incomplete`,
			true, false, true).Scan(&reports).Error; err != nil {
		return api.UsageByModel{}, err
	}
	return api.UsageByModel{
		Buckets: buckets, Reported: reports.Reported, Incomplete: reports.Incomplete,
	}, nil
}
