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
)

// WriteContextChange persists the next native restart and transcript marker together.
func (s *Records) WriteContextChange(ctx context.Context, sessionID string, change api.ContextChange, started time.Time) error {
	return s.db.For(ctx).WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var row conversationschema.Conversation
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Select("context_id").
			Where("id = ? AND status IN ?", sessionID, []sessionstate.Status{sessionstate.Starting, sessionstate.Running}).Take(&row).Error; err != nil {
			return err
		}
		// A restarted chat can already be running under the same session ID.
		if err := s.checkTurn(tx, sessionID, change.TurnID, change.Claim); err != nil {
			return err
		}
		updates := map[string]any{
			"context_reset_pending": change.Pending, "context_reset_turn_id": "", "last_active_at": &started,
			"history_revision": gorm.Expr("history_revision + 1"),
		}
		status := messageapi.ConversationMessageStatusContextCompact
		if change.NewContext {
			status = messageapi.ConversationMessageStatusContextNew
			row.ContextID = change.TurnID
			updates["context_id"] = row.ContextID
		}
		if err := tx.Model(&conversationschema.Conversation{}).Where("id = ?", sessionID).Updates(updates).Error; err != nil {
			return err
		}
		marker := conversationschema.ConversationMessage{
			ID: change.TurnID, TurnID: change.TurnID, SessionID: sessionID, ContextID: row.ContextID, Role: messageapi.ConversationMessageRoleSystem,
			Content: change.Text, Status: status,
		}
		if change.Admitted {
			return publishQueuedUser(tx, &marker)
		}
		return tx.Create(&marker).Error
	})
}
