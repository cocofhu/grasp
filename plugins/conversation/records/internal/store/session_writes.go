package store

import (
	"context"
	"crypto/subtle"
	"errors"
	"net/http"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	apperr "github.com/cocofhu/grasp/kernel/errors"
	"github.com/cocofhu/grasp/plugins/conversation/records/api"
	sessionavatar "github.com/cocofhu/grasp/plugins/conversation/records/api/avatar"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/sessionstate"
	conversationschema "github.com/cocofhu/grasp/plugins/conversation/records/schema"
)

// CreateSession persists a session without an external request key.
func (s *Records) CreateSession(row *api.Session) error {
	return s.CreateSessionWithKey(context.Background(), "", row)
}

// CreateSessionWithKey commits a fresh identity and its idempotency key together.
func (s *Records) CreateSessionWithKey(ctx context.Context, key string, row *api.Session) error {
	db := s.db.For(ctx).WithContext(ctx)
	avatar := sessionavatar.Random()
	row.AvatarShape, row.AvatarColor = avatar.Shape, avatar.Color
	if key == "" {
		return db.Create((*conversationschema.Conversation)(row)).Error
	}
	return db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Create(&conversationschema.ConversationCreationKey{Digest: key, SessionID: &row.ID}).Error; err != nil {
			return err
		}
		return tx.Create((*conversationschema.Conversation)(row)).Error
	})
}

// LockHandoffSource guards publication against a concurrent stop, restart
// or token rotation. The caller holds the transaction until FIFO admission.
func (s *Records) LockHandoffSource(ctx context.Context, source *api.Session) error {
	var row conversationschema.Conversation
	err := s.db.For(ctx).WithContext(ctx).Clauses(clause.Locking{Strength: "UPDATE"}).
		Select("tool_token", "status", "workspace_deleted").
		Where("id = ? AND user_id = ? AND project_id = ?", source.ID, source.UserID, source.ProjectID).Take(&row).Error
	if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
		return err
	}
	if row.WorkspaceDeleted || row.Status != sessionstate.Running || source.ToolToken == "" ||
		subtle.ConstantTimeCompare([]byte(row.ToolToken), []byte(source.ToolToken)) != 1 {
		return apperr.New(http.StatusForbidden, apperr.AccessDenied, "handoff source is no longer active", nil)
	}
	return nil
}

// CreationSessionID returns an empty ID only for a previously unseen request.
func (s *Records) CreationSessionID(ctx context.Context, key string) (string, error) {
	var row conversationschema.ConversationCreationKey
	err := s.db.For(ctx).WithContext(ctx).Where("digest = ?", key).Take(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	if row.SessionID == nil {
		return "", apperr.New(http.StatusConflict, apperr.RequestConflict, "session was deleted", nil)
	}
	return *row.SessionID, nil
}

// UpdatePresentation writes only changed fields. A simultaneous title edit
// cannot undo an avatar change, and an avatar edit never restores an old title.
func (s *Records) UpdatePresentation(ctx context.Context, id, user string, patch api.SessionPatch) error {
	changes := make(map[string]any, 3)
	if patch.Title != nil {
		changes["title"] = *patch.Title
	}
	if patch.Avatar != nil {
		changes["avatar_shape"] = patch.Avatar.Shape
		changes["avatar_color"] = patch.Avatar.Color
	}
	return s.db.For(ctx).WithContext(ctx).Model(&conversationschema.Conversation{}).
		Where("id = ? AND user_id = ? AND workspace_deleted = ?", id, user, false).Updates(changes).Error
}

// DeleteSessionRows keeps the key reserved and rolls back all deletions if
// another request has since reopened the session or begun releasing its worker.
func (s *Records) DeleteSessionRows(ctx context.Context, row *api.Session, deleteChanges func(context.Context, *gorm.DB, string) error) error {
	return s.db.For(ctx).WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		// Lock retained siblings in a stable order before deleting any of
		// them. Concurrent deletions must agree which one retires the archive.
		if row.WorkspaceDeleted {
			var siblings []conversationschema.Conversation
			if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Select("id").
				Where("user_id = ? AND project_id = ? AND space_id = ? AND workspace_deleted = ?", row.UserID, row.ProjectID, row.SpaceID, true).
				Order("id").Find(&siblings).Error; err != nil {
				return err
			}
		}
		return deleteSessionRows(ctx, tx, row, deleteChanges)
	})
}

func deleteSessionRows(ctx context.Context, tx *gorm.DB, row *api.Session, deleteChanges func(context.Context, *gorm.DB, string) error) error {
	id := row.ID
	deleted := tx.Where("id = ? AND status = ? AND chat_version = ?", id, row.Status, row.ChatVersion).Delete(&conversationschema.Conversation{})
	if deleted.Error != nil {
		return deleted.Error
	}
	if deleted.RowsAffected != 1 {
		return apperr.New(http.StatusConflict, apperr.RequestConflict, "session changed during deletion", nil)
	}
	if err := tx.Model(&conversationschema.ConversationCreationKey{}).Where("session_id = ?", id).Update("session_id", nil).Error; err != nil {
		return err
	}
	if err := tx.Model(&conversationschema.ConversationAttachment{}).Where("session_id = ?", id).Update("release_at", time.Now()).Error; err != nil {
		return err
	}
	if err := tx.Delete(&conversationschema.ConversationMessage{}, "session_id = ?", id).Error; err != nil {
		return err
	}
	return deleteChanges(ctx, tx, id)
}
