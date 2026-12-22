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

func (s *FileDeliveryReplies) AppendDeliveryToReply(ctx context.Context, sessionID, turnID, contextID string, file artifactapi.Attachment) error {
	db := s.db.For(ctx)
	var reply conversationschema.ConversationMessage
	id := "reply:" + turnID
	err := db.Where("id = ?", id).First(&reply).Error
	if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
		return err
	}
	if errors.Is(err, gorm.ErrRecordNotFound) {
		reply = conversationschema.ConversationMessage{TenantID: database.TenantID(db), ID: id, SessionID: sessionID, Role: models.ConversationMessageRoleAssistant, TurnID: turnID, ContextID: contextID, CreatedAt: time.Now()}
	}
	reply.Files = append(reply.Files, models.ArtifactAttachment{
		ArtifactID: file.ArtifactID, Revision: file.Revision, Name: file.Name, Kind: models.ArtifactKind(file.Kind),
		MimeType: file.MimeType, SizeBytes: file.SizeBytes, Caption: file.Caption,
	})
	return db.Save(&reply).Error
}
