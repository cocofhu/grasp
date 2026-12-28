package storage

import (
	"context"
	"encoding/json"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	sandboxapi "github.com/cocofhu/grasp/plugins/sandbox/records/api"
	"github.com/cocofhu/grasp/plugins/sandbox/records/schema"
	"github.com/cocofhu/grasp/plugins/storage/database"
)

type MetricsHistory struct{ db database.Handle }

func NewHistory(db *gorm.DB) MetricsHistory { return MetricsHistory{database.NewHandle(db)} }

func (h MetricsHistory) Save(ctx context.Context, id string, step int64, points []sandboxapi.MetricPoint) error {
	if len(points) == 0 {
		return nil
	}
	var rows []schema.SandboxMetricBucket
	for _, point := range points {
		data, err := json.Marshal(point.Values)
		if err != nil {
			return err
		}
		rows = append(rows, schema.SandboxMetricBucket{ProjectID: id, Step: step, Bucket: point.At, Summary: data})
	}
	return h.db.For(ctx).WithContext(ctx).Clauses(clause.OnConflict{UpdateAll: true}).Create(&rows).Error
}

// Range uses the caller's bounded interval and the unique (project, step, bucket)
// key. A seven-day request needs all 2016 five-minute buckets before rollup.
func (h MetricsHistory) Range(ctx context.Context, id string, step, from, to int64) ([]sandboxapi.MetricPoint, error) {
	var rows []schema.SandboxMetricBucket
	if err := h.db.For(ctx).WithContext(ctx).Where("project_id = ? AND step = ? AND bucket >= ? AND bucket < ?", id, step, from, to).Order("bucket").Find(&rows).Error; err != nil {
		return nil, err
	}
	out := make([]sandboxapi.MetricPoint, 0, len(rows))
	for _, row := range rows {
		p := sandboxapi.MetricPoint{At: row.Bucket}
		if err := json.Unmarshal(row.Summary, &p.Values); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, nil
}

func (h MetricsHistory) Expire(ctx context.Context, now time.Time) error {
	for step, days := range map[int64]int{60000: 1, 300000: 7, 1800000: 30} {
		if err := h.db.For(ctx).WithContext(ctx).Where("step = ? AND bucket < ?", step, now.AddDate(0, 0, -days).UnixMilli()).Delete(&schema.SandboxMetricBucket{}).Error; err != nil {
			return err
		}
	}
	return nil
}
