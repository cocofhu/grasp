package store

import (
	"context"
	"encoding/json"
	"errors"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	messageapi "github.com/cocofhu/grasp/plugins/conversation/records/api/message"
	conversationturn "github.com/cocofhu/grasp/plugins/conversation/records/api/turn"
	conversationschema "github.com/cocofhu/grasp/plugins/conversation/records/schema"
	"github.com/cocofhu/grasp/plugins/storage/database"
)

// Waiting input belongs only to the FIFO. In particular it must not grant
// access to a reference or enter a running turn's history or reset prompt.
func publishedMessages(db *gorm.DB) *gorm.DB {
	return db.Where("status IS NULL OR status <> ?", messageapi.ConversationMessageStatusQueued)
}

func queuedUsers(db *gorm.DB, sessionID string) *gorm.DB {
	return db.Model(&conversationschema.ConversationMessage{}).
		Where("session_id = ? AND role = ? AND status = ?", sessionID, messageapi.ConversationMessageRoleUser, messageapi.ConversationMessageStatusQueued)
}

// SaveQueuedUser joins the admission transaction after the session lock.
// A receipt must never certify a skipped insert, even on a successful SQL call.
func (s *Records) SaveQueuedUser(ctx context.Context, sessionID string, input conversationturn.UserTurn) error {
	if !database.InTransaction(ctx) || input.ID == "" {
		return gorm.ErrInvalidData
	}
	db := s.db.For(ctx).WithContext(ctx)
	insert := func(tx *gorm.DB) error {
		result := tx.Create(&conversationschema.ConversationMessage{
			ID: input.ID, SessionID: sessionID, Role: messageapi.ConversationMessageRoleUser,
			Status: messageapi.ConversationMessageStatusQueued, Content: input.Text,
			Images: input.Images, Annotations: input.Annotations, References: input.References,
		})
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected != 1 {
			return gorm.ErrInvalidData
		}
		if input.Sender != "" {
			return tx.Create(&conversationschema.ConversationSender{
				MessageID: input.ID, SessionID: sessionID, Username: input.Sender,
			}).Error
		}
		return nil
	}
	// Retry a failed statement once behind a savepoint. Never repeat
	// admission, attachment ingestion, dispatch or an uncertain commit.
	err := db.Transaction(insert)
	if err != nil && !errors.Is(err, gorm.ErrInvalidData) && ctx.Err() == nil {
		return insert(db)
	}
	return err
}

// DeleteQueuedUsers retires only unpublished input. An already dispatched
// message, a handoff and a terminal reply all have their own settlement paths.
func (s *Records) DeleteQueuedUsers(ctx context.Context, sessionID string, ids []string) error {
	db := s.db.For(ctx).WithContext(ctx)
	if messageapi.IsProjectChat(sessionID) {
		drafts := queuedUsers(db, sessionID).Select("id").Where("id IN ?", ids)
		if err := db.Where("session_id = ? AND message_id IN (?)", sessionID, drafts).Delete(&conversationschema.ConversationSender{}).Error; err != nil {
			return err
		}
	}
	return queuedUsers(db, sessionID).
		Where("id IN ?", ids).Delete(&conversationschema.ConversationMessage{}).Error
}

// Publish in execution order, which can differ from both request order and
// the order of completed replies. Keep the original message and payloads.
func publishQueuedUser(tx *gorm.DB, row *conversationschema.ConversationMessage) error {
	updates := map[string]any{
		"context_id": row.ContextID, "status": row.Status, "role": row.Role, "turn_id": row.TurnID,
		"error": row.Error, "message_references": nil,
	}
	if len(row.References) != 0 {
		pinned, err := json.Marshal(row.References)
		if err != nil {
			return err
		}
		updates["message_references"] = string(pinned)
	}
	// Preserve the original sequence unless a reply or a reordered waiter
	// has already entered this session's transcript after the draft.
	draft := queuedUsers(tx, row.SessionID).Select("sequence").Where("id = ?", row.ID)
	var later []uint64
	if err := publishedMessages(tx).Model(&conversationschema.ConversationMessage{}).
		Where("session_id = ? AND sequence > (?)", row.SessionID, draft).Limit(1).Pluck("sequence", &later).Error; err != nil {
		return err
	}
	if len(later) != 0 {
		if tx.Name() == postgresDialectName {
			updates["sequence"] = gorm.Expr("DEFAULT")
		} else {
			// SQLite and MySQL do not generate a new identity on UPDATE.
			var tail conversationschema.ConversationMessage
			if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Select("sequence").
				Order("sequence desc").Take(&tail).Error; err != nil {
				return err
			}
			updates["sequence"] = tail.Sequence + 1
		}
	}
	result := queuedUsers(tx, row.SessionID).Where("id = ?", row.ID).Updates(updates)
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected != 1 {
		return gorm.ErrInvalidData
	}
	return nil
}
