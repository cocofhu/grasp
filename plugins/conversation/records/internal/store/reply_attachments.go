package store

import (
	"context"
	"errors"
	"time"

	"gorm.io/gorm"

	artifactapi "github.com/cocofhu/grasp/internal/conversationwire/artifact/api"
	"github.com/cocofhu/grasp/internal/models"
	conversationschema "github.com/cocofhu/grasp/plugins/conversation/records/schema"
	"github.com/cocofhu/grasp/plugins/storage/database"
)

type FileDeliveryReplies struct{ db database.Handle }

func NewFileDeliveryReplies(db *gorm.DB) *FileDeliveryReplies {
	return &FileDeliveryReplies{db: database.NewHandle(db)}
}

// LockReply follows the same session -> execution -> message order as
// SaveTurnResult. A receipt can only be installed for the bound session.
func (s *FileDeliveryReplies) LockReply(ctx context.Context, target artifactapi.DeliveryTarget) error {
	db := s.db.For(ctx)
	if err := lockTurnSession(db, target.SessionID); err != nil {
		return err
	}
	if target.Claim != "" {
		var row conversationschema.Conversation
		return db.Select("id").Where("id = ? AND sandbox_id = ? AND context_id = ? AND status = ?", target.SessionID, target.SandboxID, target.ContextID, models.ConversationStatusRunning).Take(&row).Error
	}
	return nil
}

func (s *FileDeliveryReplies) patch(ctx context.Context, sessionID, turnID, contextID string, cols []string, change func(*conversationschema.ConversationMessage)) error {
	db := s.db.For(ctx)
	id := "reply:" + turnID
	var reply conversationschema.ConversationMessage
	err := db.Where("session_id = ? AND id = ?", sessionID, id).Take(&reply).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		reply = conversationschema.ConversationMessage{ID: id, SessionID: sessionID, Role: models.ConversationMessageRoleAssistant, TurnID: turnID, ContextID: contextID, CreatedAt: time.Now()}
		change(&reply)
		return db.Create(&reply).Error
	}
	if err != nil {
		return err
	}
	if reply.TurnID != turnID || reply.ContextID != contextID || reply.Status != models.ConversationMessageStatusUnset {
		return errors.New("turn already settled")
	}
	change(&reply)
	return db.Model(&reply).Select(cols).Updates(&reply).Error
}

// A later call of the same tool replaces just its own output.
func (s *FileDeliveryReplies) StoreInteraction(ctx context.Context, target artifactapi.DeliveryTarget, questions []models.ReactQuestion, forms []models.ReactForm) error {
	return s.patch(ctx, target.SessionID, target.TurnID, target.ContextID, []string{"questions", "forms"}, func(reply *conversationschema.ConversationMessage) {
		if questions != nil {
			reply.Questions = questions
		}
		if forms != nil {
			reply.Forms = forms
		}
	})
}

func (s *FileDeliveryReplies) AppendDeliveryToReply(ctx context.Context, sessionID, turnID, contextID string, file artifactapi.Attachment) error {
	if err := s.patch(ctx, sessionID, turnID, contextID, []string{"files"}, func(reply *conversationschema.ConversationMessage) {
		reply.Files = append(reply.Files, models.ArtifactAttachment{
			ArtifactID: file.ArtifactID, Revision: file.Revision, Name: file.Name, Kind: models.ArtifactKind(file.Kind),
			MimeType: file.MimeType, SizeBytes: file.SizeBytes, Caption: file.Caption,
		})
	}); err != nil {
		return err
	}
	return advanceHistory(s.db.For(ctx), sessionID)
}
