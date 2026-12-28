package store

import (
	"context"
	"slices"

	"gorm.io/gorm"

	"github.com/cocofhu/grasp/plugins/conversation/records/api"
	messageapi "github.com/cocofhu/grasp/plugins/conversation/records/api/message"
	conversationschema "github.com/cocofhu/grasp/plugins/conversation/records/schema"
)

// ChatGroup returns a main chat followed by its side chats. Use the same
// root rule as workspaceChats in the web client. A closed main stays the
// parent. A separate checkout under the same task always has its own root.
func (s *Records) ChatGroup(ctx context.Context, id string) ([]api.Session, error) {
	db := s.db.For(ctx).WithContext(ctx)
	var source conversationschema.Conversation
	err := db.Select("id", "user_id", "tenant_id", "project_id", "space_id", "workspace_deleted").Where("id = ?", id).Limit(1).Find(&source).Error
	if err != nil || source.UserID == "" || source.ProjectID == "" || source.SpaceID == "" || source.WorkspaceDeleted {
		return nil, err
	}
	var rows []conversationschema.Conversation
	err = ownedSessions(db, source.UserID).
		Select("id", "source_session_id", "title", "agent_name", "status", "created_at", "sandbox_id", "chat_id").
		Where("tenant_id = ? AND project_id = ? AND space_id = ? AND workspace_deleted = ?", source.TenantID, source.ProjectID, source.SpaceID, false).
		Order("created_at, id").Find(&rows).Error
	if err != nil || len(rows) == 0 {
		return nil, err
	}
	ids := make(map[string]bool, len(rows))
	for _, r := range rows {
		ids[r.ID] = true
	}
	if !ids[id] {
		return nil, nil
	}
	root := slices.IndexFunc(rows, func(r conversationschema.Conversation) bool { return !ids[r.SourceSessionID] })
	if root > 0 {
		rows[0], rows[root] = rows[root], rows[0]
	}
	return sessionsFromRows(rows), nil
}

// DialogueAfter projects only published text. Cursors are message IDs,
// checked in the target conversation, never global sequence numbers.
func (s *Records) DialogueAfter(ctx context.Context, id, after string, limit int) ([]conversationschema.ConversationMessage, error) {
	db := s.db.For(ctx).WithContext(ctx)
	dialogue := func() *gorm.DB {
		return publishedMessages(db).Model(&conversationschema.ConversationMessage{}).Where("session_id = ? AND role IN ?", id, []messageapi.ConversationMessageRole{messageapi.ConversationMessageRoleUser, messageapi.ConversationMessageRoleAssistant})
	}
	q := dialogue()
	if after != "" {
		var anchor conversationschema.ConversationMessage
		if err := dialogue().Select("sequence").Where("id = ?", after).Take(&anchor).Error; err != nil {
			return nil, err
		}
		q = q.Where("sequence > ?", anchor.Sequence)
	}
	var rows []conversationschema.ConversationMessage
	err := q.Select("id", "role", "content", "status", "turn_id").Order("sequence").Limit(limit).Find(&rows).Error
	return rows, err
}
