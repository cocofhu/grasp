package store

import (
	"context"
	"errors"

	"github.com/cocofhu/grasp/plugins/conversation/records/api"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/attachments"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/sessionstate"
	conversationschema "github.com/cocofhu/grasp/plugins/conversation/records/schema"
)

// SaveArtifactPin checks the chat's ownership and current resident at write time.
func (s *Records) SaveArtifactPin(ctx context.Context, chat api.ChatBinding, ref attachments.FileRef) error {
	result := ownedSessions(s.db.For(ctx).WithContext(ctx), chat.UserID).
		Where("id = ? AND project_id = ? AND sandbox_id = ? AND status = ?",
			chat.ID, chat.ProjectID, chat.SandboxID, sessionstate.Running).
		Where("chat_id = ? AND chat_version = ? AND tool_token = ?", chat.ChatID, chat.ChatVersion, chat.ToolToken).
		Select("PreviewArtifact").UpdateColumns(conversationschema.Conversation{PreviewArtifact: &ref})
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected == 0 {
		return errors.New("session is not active")
	}
	return nil
}
