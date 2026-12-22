package store

import (
	"context"

	"gorm.io/gorm/clause"

	conversationschema "github.com/cocofhu/grasp/plugins/conversation/records/schema"
)

// LockSession serializes first writes to a session namespace in the caller's
// transaction. Ephemeral platform probes have no associated session row.
func (s *Records) LockSession(ctx context.Context, id string) error {
	var row struct{ ID string }
	return s.db.For(ctx).WithContext(ctx).Model(&conversationschema.Conversation{}).Select("id").
		Clauses(clause.Locking{Strength: "UPDATE"}).Where("id = ?", id).Find(&row).Error
}
