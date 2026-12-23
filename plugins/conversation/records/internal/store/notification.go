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
func (s *Records) TerminalSessions(user string) ([]api.TerminalSession, error) {
	var rows []api.TerminalSession
	err := s.terminalSessions(user).Select("id, title, status, created_at, updated_at").
		Order("updated_at DESC, id DESC").Find(&rows).Error
	return rows, err
}

func (s *Records) HasTerminalSession(user, id string) (bool, error) {
	var count int64
	err := s.terminalSessions(user).Where("id = ?", id).Count(&count).Error
	return count == 1, err
}
