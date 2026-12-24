package store

import (
	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/cocofhu/grasp/plugins/conversation/records/api/sessionstate"
)

// TerminalSessions keeps the owner and lifecycle predicates in the records
// module. The caller can aggregate or page this projection in the database.
func (s *Records) TerminalSessions(user, sessionID string) clause.Expression {
	query := ownedSessions(s.connection(), user).
		Select("id, title, status, COALESCE(restarts, 0) AS restarts, created_at, updated_at, closed_at, COALESCE(closed_at, updated_at, created_at) AS finished_at").
		Where("status IN ?", []sessionstate.Status{sessionstate.Closed, sessionstate.Error})
	if sessionID != "" {
		query = query.Where("id = ?", sessionID)
	}
	return gorm.Expr("(?)", query)
}
