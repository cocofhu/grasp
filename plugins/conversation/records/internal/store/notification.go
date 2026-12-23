package store

import (
	"context"

	"gorm.io/gorm"

	"github.com/cocofhu/grasp/plugins/conversation/records/api"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/sessionstate"
	conversationschema "github.com/cocofhu/grasp/plugins/conversation/records/schema"
)

func (s *Records) terminalSessions(user string) *gorm.DB {
	return s.db.For(context.Background()).Model(&conversationschema.Conversation{}).
		Where("user_id = ? AND status IN ?", user, []sessionstate.Status{sessionstate.Closed, sessionstate.Error})
}

// TerminalSessions returns only inbox fields in a deterministic order.
func (s *Records) TerminalSessions(user, sessionID string) ([]api.TerminalSession, error) {
	var rows []api.TerminalSession
	query := s.terminalSessions(user)
	if sessionID != "" {
		query = query.Where("id = ?", sessionID)
	}
	err := query.Select("id, title, status, created_at, updated_at, closed_at").
		Order("COALESCE(closed_at, updated_at) DESC, id DESC").Find(&rows).Error
	return rows, err
}
