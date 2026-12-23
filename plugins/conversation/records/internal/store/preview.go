package store

import (
	"context"
	"errors"

	"github.com/cocofhu/grasp/plugins/conversation/records/api"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/sessionstate"
	conversationschema "github.com/cocofhu/grasp/plugins/conversation/records/schema"
)

// PinPreview checks the chat's ownership and current resident at write time.
func (s *Records) PinPreview(ctx context.Context, chat api.ChatBinding, name string) error {
	result := s.db.For(ctx).WithContext(ctx).Model(&conversationschema.Conversation{}).
		Where("id = ? AND user_id = ? AND project_id = ? AND sandbox_id = ? AND status = ?",
			chat.ID, chat.UserID, chat.ProjectID, chat.SandboxID, sessionstate.Running).
		UpdateColumn("preview_artifact", name)
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected == 0 {
		return errors.New("session is not active")
	}
	return nil
}
