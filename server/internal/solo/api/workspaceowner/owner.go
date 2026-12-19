// Package workspaceowner exposes the Solo row lock used by workspace changes.
package workspaceowner

import (
	"github.com/cocofhu/grasp/internal/models"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// Lock selects the Solo session row for update in the caller's transaction.
func Lock(tx *gorm.DB, id string) error {
	return tx.Model(&models.SoloSession{}).Clauses(clause.Locking{Strength: "UPDATE"}).Select("id").Where("id = ?", id).
		Take(&struct{ ID string }{}).Error
}
