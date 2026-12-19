// Package workspaceowner exposes the Conversation row lock used by workspace changes.
package workspaceowner

import (
	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/cocofhu/grasp/internal/models"
)

// Lock selects the Conversation row for update in the caller's transaction.
func Lock(tx *gorm.DB, id string) error {
	return tx.Model(&models.Conversation{}).Clauses(clause.Locking{Strength: "UPDATE"}).Select("id").Where("id = ?", id).
		Take(&struct{ ID string }{}).Error
}
