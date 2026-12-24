package store

import (
	"context"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/cocofhu/grasp/plugins/conversation/records/api"
	messageapi "github.com/cocofhu/grasp/plugins/conversation/records/api/message"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/sessionstate"
	conversationschema "github.com/cocofhu/grasp/plugins/conversation/records/schema"
	"github.com/cocofhu/grasp/plugins/storage/sqlutil"
)

// PendingChatCloses retains the incarnation, not just the session ID, so a
// delayed retry cannot terminate a conversation that has since been restarted.
func (s *Records) PendingChatCloses(ctx context.Context) ([]api.Session, error) {
	var rows []conversationschema.Conversation
	err := s.db.For(ctx).WithContext(ctx).
		Where("status = ?", sessionstate.Closing).Order("updated_at, id").Find(&rows).Error
	return sessionsFromRows(rows), err
}

func (s *Records) SaveConversationCloseError(row *api.Session, message string) error {
	return s.connection().Model(&conversationschema.Conversation{}).
		Where("id = ? AND chat_version = ? AND status = ?", row.ID, row.ChatVersion, sessionstate.Closing).
		Update("error", message).Error
}

// LockChatAdmission serializes submission with close, restart and deletion.
func (s *Records) LockChatAdmission(ctx context.Context, id, chatID string, version uint64, sandboxID uint) (bool, error) {
	var row conversationschema.Conversation
	result := s.db.For(ctx).WithContext(ctx).Clauses(clause.Locking{Strength: "UPDATE"}).
		Select("id").Where("id = ? AND chat_id = ? AND chat_version = ? AND sandbox_id = ?", id, chatID, version, sandboxID).
		Where("status IN ?", []sessionstate.Status{sessionstate.Running, sessionstate.Starting}).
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
	if next.Status == sessionstate.Closed {
		values["closed_at"] = sqlutil.WallTime(s.db.For(ctx))
	}
	if next.ChatID != old.ChatID && next.ChatID != "" {
		// A fresh CLI home has no native context. Preserve explicit commands,
		// but never let an earlier worker consume the new worker's reset.
		if next.ContextResetPending == "" {
			var message conversationschema.ConversationMessage
			history := s.historyQuery(ctx, old.ID, old.ContextID).Select("id").
				Where("role IN ?", []messageapi.ConversationMessageRole{messageapi.ConversationMessageRoleUser, messageapi.ConversationMessageRoleAssistant}).
				Limit(1).Find(&message)
			if history.Error != nil {
				return false, history.Error
			}
			if history.RowsAffected != 0 {
				next.ContextResetPending = messageapi.ContextRestore
			}
		}
		next.ContextResetTurnID = ""
		values["context_reset_pending"] = next.ContextResetPending
		values["context_reset_turn_id"] = next.ContextResetTurnID
	}
	changed := false
	err := s.db.For(ctx).WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		result := tx.Model(&conversationschema.Conversation{}).
			Where("id = ? AND chat_id = ? AND status = ? AND restarts = ?", old.ID, old.ChatID, old.Status, old.Restarts).
			Where("chat_version = ? AND tool_token = ? AND sandbox_id = ?", old.ChatVersion, old.ToolToken, old.SandboxID).Updates(values)
		changed = result.RowsAffected == 1
		if result.Error != nil || !changed || next.Status != sessionstate.Closed {
			return result.Error
		}
		return tx.Model(&conversationschema.ConversationAttachment{}).Where("session_id = ? AND release_at IS NOT NULL", old.ID).Update("release_at", now).Error
	})
	if err != nil || !changed {
		return false, err
	}
	next.ChatVersion = old.ChatVersion + 1
	return true, nil
}
