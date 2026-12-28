package store

import (
	"context"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/cocofhu/grasp/plugins/conversation/records/api"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/sessionstate"
	conversationschema "github.com/cocofhu/grasp/plugins/conversation/records/schema"
)

// ownedSessions binds the owner before paging, joining, locking or writing.
// An empty owner selects only internal sessions. It never disables the filter.
func ownedSessions(db *gorm.DB, owner string) *gorm.DB {
	return db.Model(&conversationschema.Conversation{}).Where("user_id = ?", owner)
}

// ArtifactSessions supplies just the session ID and title for the owner's
// catalog. Retained histories keep their files. Internal sessions stay private.
func (s *Records) ArtifactSessions(ctx context.Context, user string) clause.Expression {
	query := ownedSessions(s.db.For(ctx).WithContext(ctx), user).
		Select("id", "title").Where("user_id <> ''")
	return gorm.Expr("(?)", query)
}

// HandoffCandidates scans the canonical session keys, independent of how
// many views display each Chat. Only project membership, availability and
// selection fields are needed. No transcript or attachment join is involved.
func (s *Records) HandoffCandidates(ctx context.Context, source *api.Session, after string, limit int) ([]api.Session, error) {
	if source == nil || source.UserID == "" || source.ProjectID == "" || source.ID == "" || source.SandboxID == 0 || limit <= 0 {
		return nil, nil
	}
	var rows []conversationschema.Conversation
	err := ownedSessions(s.db.For(ctx).WithContext(ctx), source.UserID).
		Where("project_id = ? AND sandbox_id = ?", source.ProjectID, source.SandboxID).
		Where("status = ? AND workspace_deleted = ? AND closed_at IS NULL", sessionstate.Running, false).
		Where("id <> ? AND id > ? AND chat_id <> '' AND space_id <> ''", source.ID, after).
		Select("id", "title", "user_id", "project_id", "space_id", "chat_id", "agent_name",
			"current_configuration_id", "current_model_id",
			"current_reasoning_effort", "current_service_tier").
		Order("id").Limit(limit).Find(&rows).Error
	return sessionsFromRows(rows), err
}
