package store

import (
	"context"
	"net/http"
	"slices"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	apperr "github.com/cocofhu/grasp/kernel/errors"
	"github.com/cocofhu/grasp/plugins/conversation/records/api"
	messageapi "github.com/cocofhu/grasp/plugins/conversation/records/api/message"
	conversationschema "github.com/cocofhu/grasp/plugins/conversation/records/schema"
	"github.com/cocofhu/grasp/plugins/storage/database"
)

// Keep a stable Agent name throughout automatic naming, including before
// the first prompt is published. Read the marker and title together so a
// concurrent rename cannot expose the previous first sentence.
const discoveryTitle = `CASE WHEN EXISTS (
	SELECT 1 FROM conversation_auto_titles a
	WHERE a.tenant_id = conversations.tenant_id AND a.session_id = conversations.id
) THEN agent_name ELSE title END AS title`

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
	q := db.Select("id", "source_session_id", discoveryTitle, "agent_name", "status", "created_at", "sandbox_id", "chat_id")
	return workspaceChatGroup(q, (*api.Session)(&source), false)
}

// DeletionGroup also covers retained histories, which must stay unavailable
// to the collaboration tools. A side chat can only remove itself.
func (s *Records) DeletionGroup(ctx context.Context, source *api.Session) ([]api.Session, error) {
	if source.UserID == "" || source.ProjectID == "" || source.SpaceID == "" {
		return []api.Session{*source}, nil
	}
	q := s.db.For(ctx).WithContext(ctx).
		Select("id", "user_id", "project_id", "space_id", "tenant_id", "workspace_deleted",
			"source_session_id", "status", "created_at", "sandbox_id", "chat_id", "chat_version", "restarts")
	rows, err := workspaceChatGroup(q, source, database.InTransaction(ctx))
	if err != nil {
		return nil, err
	}
	i := slices.IndexFunc(rows, func(r api.Session) bool { return r.ID == source.ID })
	if i < 0 || rows[i].ChatVersion != source.ChatVersion || rows[i].Status != source.Status {
		return nil, apperr.New(http.StatusConflict, apperr.RequestConflict, "conversation changed during deletion", nil)
	}
	if i != 0 {
		return rows[i : i+1], nil
	}
	return rows, nil
}

func workspaceChatGroup(db *gorm.DB, source *api.Session, lock bool) ([]api.Session, error) {
	q := ownedSessions(db, source.UserID).
		Where("tenant_id = ? AND project_id = ? AND space_id = ? AND workspace_deleted = ?", source.TenantID, source.ProjectID, source.SpaceID, source.WorkspaceDeleted)
	if messageapi.IsProjectChat(source.ID) {
		q = q.Where("id LIKE ?", messageapi.ProjectIDPrefix+"%")
	} else {
		q = q.Where("id NOT LIKE ?", messageapi.ProjectIDPrefix+"%")
	}
	// Lock in the same order as sharing and retirement. Choose the main
	// by creation time below, independently of the database lock order.
	if lock {
		q = q.Clauses(clause.Locking{Strength: "UPDATE"}).Order("id")
	} else {
		q = q.Order("created_at, id")
	}
	var rows []conversationschema.Conversation
	err := q.Find(&rows).Error
	if err != nil || len(rows) == 0 {
		return nil, err
	}
	ids := make(map[string]bool, len(rows))
	for _, r := range rows {
		ids[r.ID] = true
	}
	if !ids[source.ID] {
		return nil, nil
	}
	if lock {
		slices.SortStableFunc(rows, func(a, b conversationschema.Conversation) int {
			return a.CreatedAt.Compare(b.CreatedAt)
		})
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
