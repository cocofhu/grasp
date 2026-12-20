// Package workspaceowner exposes the Conversation row lock used by workspace changes.
package workspaceowner

import (
	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	conversationschema "github.com/cocofhu/grasp/internal/conversation/schema"
)

// Lock selects the Conversation row for update in the caller's transaction.
func Lock(tx *gorm.DB, id string) error {
	return tx.Model(&conversationschema.Conversation{}).Clauses(clause.Locking{Strength: "UPDATE"}).Select("id").Where("id = ?", id).
		Take(&struct{ ID string }{}).Error
}
