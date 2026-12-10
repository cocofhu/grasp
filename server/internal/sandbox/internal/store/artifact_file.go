package store

import (
	"context"

	"gorm.io/gorm/clause"
)

func (s *Records) LockFileNamespace(ctx context.Context, runID string) error {
	var row struct{ ID uint }
	return s.db.For(ctx).Table("sandboxes").Select("id").Clauses(clause.Locking{Strength: "UPDATE"}).
		Where("run_id = ?", runID).Order("id desc").Limit(1).Find(&row).Error
}
