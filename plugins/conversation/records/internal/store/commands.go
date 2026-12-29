package store

import (
	"context"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/cocofhu/grasp/plugins/conversation/records/api"
	messageapi "github.com/cocofhu/grasp/plugins/conversation/records/api/message"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/sessionstate"
	conversationturn "github.com/cocofhu/grasp/plugins/conversation/records/api/turn"
	conversationschema "github.com/cocofhu/grasp/plugins/conversation/records/schema"
)

// WriteContextChange persists the next native restart and transcript marker together.
func (s *Records) WriteContextChange(ctx context.Context, sessionID string, change api.ContextChange, started time.Time) error {
	return s.db.For(ctx).WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var row conversationschema.Conversation
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Select("context_id", "context_reset_pending").
			Where("id = ? AND status IN ?", sessionID, []sessionstate.Status{sessionstate.Starting, sessionstate.Running}).Take(&row).Error; err != nil {
			return err
		}
		// A restarted chat can already be running under the same session ID.
		if err := s.checkTurn(tx, sessionID, change.TurnID, change.Claim); err != nil {
			return err
		}
		updates := map[string]any{
			"last_active_at":   &started,
			"history_revision": gorm.Expr("history_revision + 1"),
		}
		status := messageapi.ConversationMessageStatusContextCompact
		if change.Compaction != nil {
			if change.ContextID != row.ContextID {
				return gorm.ErrRecordNotFound
			}
			// Retry only the original publication after an uncertain commit. An
			// already terminal operation can never be re-opened by a late writer.
			var prior conversationschema.ConversationMessage
			found := compactMarkers(tx, sessionID).Select("id", "status", "events", "context_id").Where("id = ?", change.TurnID).Limit(1).Find(&prior)
			if found.Error != nil {
				return found.Error
			}
			if found.RowsAffected > 0 {
				if prior.ContextID != row.ContextID || compactEvent(prior).State != change.Compaction.State {
					return gorm.ErrRecordNotFound
				}
				return nil
			}
		}
		if change.Compaction == nil || change.Compaction.State == conversationturn.CompactPending {
			if row.ContextResetPending == messageapi.ContextCommandCompact || row.ContextResetPending == messageapi.ContextRestore {
				if err := finishExcerpt(tx, sessionID, row.ContextID, conversationturn.CompactSuperseded); err != nil {
					return err
				}
			}
			if change.NewContext || row.ContextResetPending != messageapi.ContextRestore && row.ContextResetPending != messageapi.ContextCommandNew {
				updates["context_reset_pending"], updates["context_reset_turn_id"] = change.Pending, ""
			}
		}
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
		if change.Compaction != nil {
			marker.Events = compactEvents(marker.ID, *change.Compaction, 1, nil)
		}
		if !change.Admitted {
			return tx.Create(&marker).Error
		}
		if err := publishQueuedUser(tx, &marker); err != nil {
			return err
		}
		if len(marker.Events) == 0 {
			return nil
		}
		return tx.Model(&marker).Where("id = ?", marker.ID).Select("Events").Updates(&marker).Error
	})
}
