package store

import (
	"context"
	"net/http"

	"gorm.io/gorm"

	apperr "github.com/cocofhu/grasp/kernel/errors"
	"github.com/cocofhu/grasp/plugins/conversation/records/api"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/sessionstate"
	conversationschema "github.com/cocofhu/grasp/plugins/conversation/records/schema"
	"github.com/cocofhu/grasp/plugins/storage/sqlutil"
)

// WorkspaceSessions reads every matching session, including those older than
// the sidebar's page limit. No work directory or sandbox ID is used as a key.
func (s *Records) WorkspaceSessions(ctx context.Context, user, projectID string, ids []string) ([]api.Session, error) {
	return removalSessions(ownedSessions(s.db.For(ctx).WithContext(ctx), user).
		Where("project_id = ? AND space_id IN ?", projectID, ids))
}

// ProjectSessionsForRemoval includes history whose original space no longer
// exists. Never infer project-wide consent from an empty list of space IDs.
func (s *Records) ProjectSessionsForRemoval(ctx context.Context, user, projectID string) ([]api.Session, error) {
	return removalSessions(ownedSessions(s.db.For(ctx).WithContext(ctx), user).
		Where("project_id = ? AND project_id <> ''", projectID))
}

func removalSessions(q *gorm.DB) ([]api.Session, error) {
	var rows []conversationschema.Conversation
	err := q.Select("id", "user_id", "project_id", "space_id", "title", "status", "chat_version", "workspace_deleted",
		"sandbox_id", "chat_id", "restarts").
		Order("id").Find(&rows).Error
	return sessionsFromRows(rows), err
}

// RetireWorkspaceRows atomically detaches history or deletes it using the
// normal conversation cleanup. A stale session incarnation aborts the batch.
func (s *Records) RetireWorkspaceRows(ctx context.Context, rows []api.Session, remove bool, deleteChanges func(context.Context, *gorm.DB, string) error, retire func(*gorm.DB) error) error {
	db := s.db.For(ctx).WithContext(ctx)
	closedAt := sqlutil.WallTime(db)
	return db.Transaction(func(tx *gorm.DB) error {
		for i := range rows {
			row := &rows[i]
			if remove {
				if err := deleteSessionRows(ctx, tx, row, deleteChanges); err != nil {
					return err
				}
				continue
			}
			if row.WorkspaceDeleted {
				continue
			}
			change := tx.Model(&conversationschema.Conversation{}).
				Where("id = ? AND status = ? AND chat_version = ?", row.ID, row.Status, row.ChatVersion).
				UpdateColumns(map[string]any{
					"workspace_deleted": true, "status": sessionstate.Closed, "closed_at": gorm.Expr("COALESCE(closed_at, ?)", closedAt),
					"chat_version": row.ChatVersion + 1, "sandbox_id": 0,
					"chat_id": "", "work_dir": "",
				})
			if change.Error != nil {
				return change.Error
			}
			if change.RowsAffected != 1 {
				return apperr.New(http.StatusConflict, apperr.RequestConflict, "session changed during workspace removal", nil)
			}
		}
		return retire(tx)
	})
}

// OtherProjectSessions reports a count only, including any sessions whose
// original member grant has since been revoked.
func (s *Records) OtherProjectSessions(ctx context.Context, owner, id string) (int, error) {
	var count int64
	err := s.db.For(ctx).WithContext(ctx).Model(&conversationschema.Conversation{}).Where("project_id = ? AND (user_id <> ? OR user_id IS NULL)", id, owner).Count(&count).Error
	return int(count), err
}
