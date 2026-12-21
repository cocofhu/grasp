package store

import (
	"context"
	"time"

	"gorm.io/gorm/clause"

	"github.com/cocofhu/grasp/internal/conversation/api"
	conversationschema "github.com/cocofhu/grasp/internal/conversation/schema"
	"github.com/cocofhu/grasp/internal/models"
)

// PendingChatCloses retains the incarnation, not just the session ID, so a
// delayed retry cannot terminate a conversation that has since been restarted.
func (s *Records) PendingChatCloses(ctx context.Context) ([]api.Session, error) {
	var rows []conversationschema.Conversation
	err := s.db.For(ctx).WithContext(ctx).
		Where("status = ?", models.ConversationStatusClosing).Order("updated_at, id").Find(&rows).Error
	return sessionsFromRows(rows), err
}

func (s *Records) SaveConversationCloseError(row *api.Session, message string) error {
	return s.connection().Model(&conversationschema.Conversation{}).
		Where("id = ? AND chat_version = ? AND status = ?", row.ID, row.ChatVersion, models.ConversationStatusClosing).
		Update("error", message).Error
}

// LockChatAdmission serializes submission with close, restart and deletion.
func (s *Records) LockChatAdmission(ctx context.Context, id, chatID string, version uint64, sandboxID uint) (bool, error) {
	var row conversationschema.Conversation
	result := s.db.For(ctx).WithContext(ctx).Clauses(clause.Locking{Strength: "UPDATE"}).
		Select("id").Where("id = ? AND chat_id = ? AND chat_version = ? AND sandbox_id = ?", id, chatID, version, sandboxID).
		Where("status IN ?", []models.ConversationStatus{models.ConversationStatusRunning, models.ConversationStatusStarting}).
		Limit(1).Find(&row)
	return result.RowsAffected == 1, result.Error
}

// TransitionChat changes a specific session incarnation. A restart issues a
// new chat ID and tool grant in the same transaction.
func (s *Records) TransitionChat(ctx context.Context, old, next *api.Session) (bool, error) {
	now := time.Now()
	values := map[string]any{
		"status": next.Status, "tool_token": next.ToolToken, "chat_id": next.ChatID,
		"sandbox_id": next.SandboxID, "error": "", "closed_at": nil, "last_active_at": now,
		"restarts": next.Restarts, "chat_version": old.ChatVersion + 1,
	}
	if next.Status == models.ConversationStatusClosed {
		values["closed_at"] = now
	}
	result := s.db.For(ctx).WithContext(ctx).Model(&conversationschema.Conversation{}).
		Where("id = ? AND chat_id = ? AND status = ? AND restarts = ?", old.ID, old.ChatID, old.Status, old.Restarts).
		Where("chat_version = ? AND tool_token = ? AND sandbox_id = ?", old.ChatVersion, old.ToolToken, old.SandboxID).Updates(values)
	if result.Error != nil || result.RowsAffected != 1 {
		return false, result.Error
	}
	next.ChatVersion = old.ChatVersion + 1
	return true, nil
}
