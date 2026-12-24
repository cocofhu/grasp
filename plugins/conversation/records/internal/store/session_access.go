package store

import (
	"context"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	conversationschema "github.com/cocofhu/grasp/plugins/conversation/records/schema"
)

// ownedSessions binds the owner before paging, joining, locking or writing.
// An empty owner selects only internal sessions. It never disables the filter.
func ownedSessions(db *gorm.DB, owner string) *gorm.DB {
	return db.Model(&conversationschema.Conversation{}).Where("user_id = ?", owner)
}

// ArtifactSessions supplies just the session ID and title for the owner's
// catalog. Retained histories keep their files. Internal sessions stay private.
func (s *Records) ArtifactSessions(ctx context.Context, user string) clause.Expression {
	query := ownedSessions(s.db.For(ctx).WithContext(ctx), user).
		Select("id", "title").Where("user_id <> ''")
	return gorm.Expr("(?)", query)
}
