package store

import (
	"context"
	"errors"

	"github.com/cocofhu/grasp/plugins/conversation/records/api"
	conversationschema "github.com/cocofhu/grasp/plugins/conversation/records/schema"
	"github.com/cocofhu/grasp/internal/models"
)

// PinPreview checks the chat's ownership and current resident at write time.
func (s *Records) PinPreview(ctx context.Context, chat api.ChatBinding, name string) error {
	result := s.db.For(ctx).WithContext(ctx).Model(&conversationschema.Conversation{}).
		Where("id = ? AND user_id = ? AND project_id = ? AND sandbox_id = ? AND status = ?",
			chat.ID, chat.UserID, chat.ProjectID, chat.SandboxID, models.ConversationStatusRunning).
		UpdateColumn("preview_artifact", name)
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected == 0 {
		return errors.New("session is not active")
	}
	return nil
}
