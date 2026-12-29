package store

import (
	"context"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/cocofhu/grasp/plugins/conversation/records/api"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/chatref"
	messageapi "github.com/cocofhu/grasp/plugins/conversation/records/api/message"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/sessionstate"
	conversationschema "github.com/cocofhu/grasp/plugins/conversation/records/schema"
)

// ownedSessions binds the owner before paging, joining, locking or writing.
// An empty owner selects only internal sessions. It never disables the filter.
func ownedSessions(db *gorm.DB, owner string) *gorm.DB {
	return db.Model(&conversationschema.Conversation{}).Where("user_id = ?", owner)
}

func referenceSessions(ctx context.Context, db *gorm.DB, owner string) *gorm.DB {
	q := ownedSessions(db, owner)
	if project := chatref.SharedProject(ctx); project != "" {
		q = q.Where("project_id = ? AND id LIKE ?", project, messageapi.ProjectIDPrefix+"%")
	}
	return q
}

// SharedSessionIDs limits project summaries to the same audience as the chat.
// Never expose the owner's private or unrelated usage through this subquery.
func (s *Records) SharedSessionIDs(ctx context.Context, owner, project string) clause.Expression {
	q := ownedSessions(s.db.For(ctx).WithContext(ctx), owner).Select("id").
		Where("project_id = ? AND project_id <> '' AND id LIKE ?", project, messageapi.ProjectIDPrefix+"%")
	return gorm.Expr("(?)", q)
}

// ArtifactSessions supplies just the session ID and title for the owner's
// catalog. Retained histories keep their files. Internal sessions stay private.
func (s *Records) ArtifactSessions(ctx context.Context, user string) clause.Expression {
	query := referenceSessions(ctx, s.db.For(ctx).WithContext(ctx), user).
		Select("id", "title").Where("user_id <> ''")
	return gorm.Expr("(?)", query)
}

// Discovery grants access to names, not to the underlying messages. Keep
// the first sentence in user-facing views only. Select the marker and the
// title in one snapshot so a concurrent rename cannot expose the old text.
const discoveryTitle = `CASE WHEN EXISTS (
	SELECT 1 FROM conversation_auto_titles a
	WHERE a.tenant_id = conversations.tenant_id AND a.session_id = conversations.id AND a.has_text
) THEN agent_name ELSE title END AS title`

// HandoffCandidates scans the canonical session keys, independent of how
// many views display each Chat. Only project membership, availability and
// selection fields are needed. No transcript or attachment join is involved.
func (s *Records) HandoffCandidates(ctx context.Context, source *api.Session, after string, limit int) ([]api.Session, error) {
	if source == nil || source.UserID == "" || source.ProjectID == "" || source.ID == "" || source.SandboxID == 0 || limit <= 0 {
		return nil, nil
	}
	var rows []conversationschema.Conversation
	q := ownedSessions(s.db.For(ctx).WithContext(ctx), source.UserID)
	if messageapi.IsProjectChat(source.ID) {
		q = q.Where("id LIKE ?", messageapi.ProjectIDPrefix+"%")
	} else {
		q = q.Where("id NOT LIKE ?", messageapi.ProjectIDPrefix+"%")
	}
	err := q.
		Where("project_id = ? AND sandbox_id = ?", source.ProjectID, source.SandboxID).
		Where("status = ? AND workspace_deleted = ? AND closed_at IS NULL", sessionstate.Running, false).
		Where("id <> ? AND id > ? AND chat_id <> '' AND space_id <> ''", source.ID, after).
		Select("id", discoveryTitle, "user_id", "project_id", "space_id", "chat_id", "agent_name",
			"current_configuration_id", "current_model_id",
			"current_reasoning_effort", "current_service_tier").
		Order("id").Limit(limit).Find(&rows).Error
	return sessionsFromRows(rows), err
}

// PreviewSessions limits the preview catalog before pagination. Unlike the
// sidebar, registrations remain discoverable beyond the recent history cap.
func (s *Records) PreviewSessions(ctx context.Context, owner, project, space string) clause.Expression {
	q := ownedSessions(s.db.For(ctx).WithContext(ctx), owner).
		Select("id", "title", "space_id", "updated_at", "sandbox_id", "status").
		Where("user_id <> '' AND project_id = ?", project)
	if messageapi.OnlyProjectChats(ctx) {
		q = q.Where("id LIKE ?", messageapi.ProjectIDPrefix+"%")
	}
	if space != "" {
		q = q.Where("space_id = ?", space)
	}
	return gorm.Expr("(?)", q)
}

// RetainedSessionIDs is an existence check for reclaiming private preview
// objects. It includes every conversation, even closed and internal chats.
func (s *Records) RetainedSessionIDs(ctx context.Context) clause.Expression {
	return gorm.Expr("(?)", s.db.For(ctx).WithContext(ctx).Model(&conversationschema.Conversation{}).Select("id"))
}
