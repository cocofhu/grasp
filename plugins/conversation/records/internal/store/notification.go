package store

import (
	"context"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/cocofhu/grasp/plugins/conversation/records/api/sessionstate"
	conversationschema "github.com/cocofhu/grasp/plugins/conversation/records/schema"
)

// TerminalSessions keeps the owner and lifecycle predicates in the records
// module. The caller can aggregate or page this projection in the database.
func (s *Records) TerminalSessions(user, sessionID string) clause.Expression {
	query := s.db.For(context.Background()).Model(&conversationschema.Conversation{}).
		Select("id, title, status, created_at, updated_at, closed_at, COALESCE(closed_at, updated_at, created_at) AS finished_at").
		Where("user_id = ? AND status IN ?", user, []sessionstate.Status{sessionstate.Closed, sessionstate.Error})
	if sessionID != "" {
		query = query.Where("id = ?", sessionID)
	}
	return gorm.Expr("(?)", query)
}
