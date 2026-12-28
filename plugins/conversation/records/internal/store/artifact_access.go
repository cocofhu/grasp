package store

import (
	"context"
	"strconv"

	"github.com/cocofhu/grasp/plugins/conversation/records/api"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/attachments"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/chatref"
	messageapi "github.com/cocofhu/grasp/plugins/conversation/records/api/message"
	conversationschema "github.com/cocofhu/grasp/plugins/conversation/records/schema"
)

// ArtifactParticipants supplies just the current boundaries for the requested IDs.
func (s *Records) ArtifactParticipants(ctx context.Context, ids ...string) ([]api.Session, error) {
	var rows []conversationschema.Conversation
	err := s.db.For(ctx).WithContext(ctx).Model(&conversationschema.Conversation{}).
		Select("id", "tenant_id", "project_id", "user_id", "chat_id", "context_id", "workspace_deleted", "status").
		Where("id IN ? AND user_id <> ''", ids).Find(&rows).Error
	if err != nil {
		return nil, err
	}
	out := make([]api.Session, len(rows))
	for i, row := range rows {
		out[i] = api.Session(row)
	}
	return out, nil
}

// ArtifactReferences accepts only fixed versions explicitly attached to published
// user messages in the current context. A queued or failed pin grants nothing.
func (s *Records) ArtifactReferences(ctx context.Context, sessionID, contextID string) (map[attachments.FileRef]string, error) {
	var rows []conversationschema.ConversationMessage
	err := s.historyQuery(ctx, sessionID, "").Select("message_references").
		Where("context_id = ?", contextID).
		Where("role = ? AND message_references IS NOT NULL", messageapi.ConversationMessageRoleUser).Find(&rows).Error
	if err != nil {
		return nil, err
	}
	refs := make(map[attachments.FileRef]string)
	for _, row := range rows {
		for _, pin := range row.References {
			rev, err := strconv.Atoi(pin.Anchor)
			if pin.Kind == chatref.ReferenceKindArtifact && pin.ID != "" && pin.Target != "" && pin.Error == "" && err == nil && rev > 0 {
				key := attachments.FileRef{ID: pin.Target, Revision: rev}
				// Pick a stable original handle if the same file occurs in multiple messages.
				if prev := refs[key]; prev == "" || pin.ID < prev {
					refs[key] = pin.ID
				}
			}
		}
	}
	return refs, nil
}
