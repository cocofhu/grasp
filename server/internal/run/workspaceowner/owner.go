// Package workspaceowner exposes the run checks used by workspace changes.
package workspaceowner

import (
	"context"

	"github.com/cocofhu/grasp/internal/models"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// Enabled reports whether the run enables workspace changes.
func Enabled(ctx context.Context, db *gorm.DB, id string) (bool, error) {
	var count int64
	err := db.WithContext(ctx).Model(&models.Run{}).
		Where("id = ? AND workspace_changes_enabled = ?", id, true).Count(&count).Error
	return count != 0, err
}

// Lock selects the run row for update in the caller's transaction.
func Lock(tx *gorm.DB, id string) error {
	return tx.Model(&models.Run{}).Clauses(clause.Locking{Strength: "UPDATE"}).Select("id").Where("id = ?", id).
		Take(&struct{ ID string }{}).Error
}
