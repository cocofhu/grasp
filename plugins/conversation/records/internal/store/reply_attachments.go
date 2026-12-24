package store

import (
	"context"
	"errors"
	"time"

	"gorm.io/gorm"

	"github.com/cocofhu/grasp/plugins/conversation/records/api/attachments"
	messageapi "github.com/cocofhu/grasp/plugins/conversation/records/api/message"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/sessionstate"
	conversationschema "github.com/cocofhu/grasp/plugins/conversation/records/schema"
	"github.com/cocofhu/grasp/plugins/storage/database"
)

const replyFilesColumn = "files"

type FileDeliveryReplies struct{ db database.Handle }

func NewFileDeliveryReplies(db *gorm.DB) *FileDeliveryReplies {
	return &FileDeliveryReplies{db: database.NewHandle(db)}
}

// LockReply follows the same session -> execution -> message order as
// SaveTurnResult. A receipt can only be installed for the bound session.
func (s *FileDeliveryReplies) LockReply(ctx context.Context, target attachments.DeliveryTarget) error {
	db := s.db.For(ctx)
	if err := lockTurnSession(db, target.SessionID); err != nil {
		return err
	}
	if target.Claim != "" {
		var row conversationschema.Conversation
		return db.Select("id").Where("id = ? AND sandbox_id = ? AND context_id = ? AND status = ?", target.SessionID, target.SandboxID, target.ContextID, sessionstate.Running).Take(&row).Error
	}
	return nil
}

func (s *FileDeliveryReplies) patch(ctx context.Context, sessionID, turnID, contextID string, cols []string, change func(*conversationschema.ConversationMessage)) error {
	db := s.db.For(ctx)
	id := "reply:" + turnID
	var reply conversationschema.ConversationMessage
	err := db.Where("session_id = ? AND id = ?", sessionID, id).Take(&reply).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		reply = conversationschema.ConversationMessage{ID: id, SessionID: sessionID, Role: messageapi.ConversationMessageRoleAssistant, TurnID: turnID, ContextID: contextID, CreatedAt: time.Now()}
		change(&reply)
		return requireReplyWrite(db.Create(&reply))
	}
	if err != nil {
		return err
	}
	if reply.TurnID != turnID || reply.ContextID != contextID || reply.Status != messageapi.ConversationMessageStatusUnset {
		return errors.New("turn already settled")
	}
	change(&reply)
	result := db.Model(&reply).Select(cols).Updates(&reply)
	// Appending a file always changes the row. An identical interaction
	// rewrite can be a no-op on MySQL.
	if len(cols) == 1 && cols[0] == replyFilesColumn {
		return requireReplyWrite(result)
	}
	return result.Error
}

func requireReplyWrite(result *gorm.DB) error {
	if result.Error == nil && result.RowsAffected != 1 {
		return errors.New("reply write did not affect one row")
	}
	return result.Error
}

// A later call of the same tool replaces just its own output.
func (s *FileDeliveryReplies) StoreInteraction(ctx context.Context, target attachments.DeliveryTarget, questions []messageapi.ReactQuestion, forms []messageapi.ReactForm) error {
	return s.patch(ctx, target.SessionID, target.TurnID, target.ContextID, []string{"questions", "forms"}, func(reply *conversationschema.ConversationMessage) {
		if questions != nil {
			reply.Questions = questions
		}
		if forms != nil {
			reply.Forms = forms
		}
	})
}

func (s *FileDeliveryReplies) AppendDeliveryToReply(ctx context.Context, sessionID, turnID, contextID string, file attachments.Attachment) error {
	if err := s.patch(ctx, sessionID, turnID, contextID, []string{replyFilesColumn}, func(reply *conversationschema.ConversationMessage) {
		reply.Files = append(reply.Files, file.Model())
	}); err != nil {
		return err
	}
	return advanceHistory(s.db.For(ctx), sessionID)
}
