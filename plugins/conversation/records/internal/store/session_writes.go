package store

import (
	"context"
	"errors"
	"net/http"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	apperr "github.com/cocofhu/grasp/kernel/errors"
	"github.com/cocofhu/grasp/plugins/conversation/records/api"
	sessionavatar "github.com/cocofhu/grasp/plugins/conversation/records/api/avatar"
	messageapi "github.com/cocofhu/grasp/plugins/conversation/records/api/message"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/sessionstate"
	conversationschema "github.com/cocofhu/grasp/plugins/conversation/records/schema"
)

// CreateSession persists a session without an external request key.
func (s *Records) CreateSession(row *api.Session) error {
	return s.CreateSessionWithKey(context.Background(), "", row)
}

func creationConflict() error {
	return apperr.New(http.StatusConflict, apperr.RequestConflict, "creation id already used", nil)
}

// ReserveCreation runs inside the workspace insertion transaction. The unique
// owner-scoped key serializes even requests operating on different projects.
func (s *Records) ReserveCreation(ctx context.Context, key, digest string) error {
	return reserveCreation(s.db.For(ctx).WithContext(ctx), key, digest)
}

func reserveCreation(tx *gorm.DB, key, digest string) error {
	entry := conversationschema.ConversationCreationKey{Digest: key, PendingDigest: &digest}
	if err := tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&entry).Error; err != nil {
		return err
	}
	// Use a current read even if the transaction already read the project
	// under repeatable read. A published or deleted key cannot be reused.
	var stored conversationschema.ConversationCreationKey
	if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("digest = ?", key).Take(&stored).Error; err != nil {
		return err
	}
	if stored.PendingDigest == nil || *stored.PendingDigest != digest {
		return creationConflict()
	}
	return nil
}

// CreateSessionWithKey commits a fresh identity and its idempotency key together.
func (s *Records) CreateSessionWithKey(ctx context.Context, key string, row *api.Session) error {
	db := s.db.For(ctx).WithContext(ctx)
	avatar := sessionavatar.Random()
	row.AvatarShape, row.AvatarColor = avatar.Shape, avatar.Color
	create := func(tx *gorm.DB) error {
		if err := tx.Create((*conversationschema.Conversation)(row)).Error; err != nil || !row.AutoTitle {
			return err
		}
		return tx.Create(&conversationschema.ConversationAutoTitle{SessionID: row.ID}).Error
	}
	if key == "" && !row.AutoTitle {
		return create(db)
	}
	return db.Transaction(func(tx *gorm.DB) error {
		if key == "" {
			return create(tx)
		}
		if err := reserveCreation(tx, key, row.CreateDigest); err != nil {
			return err
		}
		bound := tx.Model(&conversationschema.ConversationCreationKey{}).
			Where("digest = ? AND session_id IS NULL AND pending_digest = ?", key, row.CreateDigest).
			Updates(map[string]any{"session_id": row.ID, "pending_digest": nil})
		if bound.Error != nil {
			return bound.Error
		}
		if bound.RowsAffected != 1 {
			return creationConflict()
		}
		return create(tx)
	})
}

// LockHandoffSource guards publication against a concurrent stop, restart
// or reassignment. The caller holds the transaction until FIFO admission.
func (s *Records) LockHandoffSource(ctx context.Context, source *api.Session) error {
	var row conversationschema.Conversation
	err := ownedSessions(s.db.For(ctx).WithContext(ctx), source.UserID).Clauses(clause.Locking{Strength: "UPDATE"}).
		Select("id", "user_id", "project_id", "space_id", "agent_name", "closed_at", "chat_id", "chat_version", "sandbox_id", "status", "workspace_deleted",
			"current_configuration_id", "current_model_id", "current_reasoning_effort", "current_service_tier").
		Where("id = ? AND project_id = ?", source.ID, source.ProjectID).Take(&row).Error
	if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
		return err
	}
	if row.ID != source.ID || row.UserID != source.UserID || row.ProjectID != source.ProjectID || row.SpaceID != source.SpaceID ||
		row.AgentName != source.AgentName || row.ClosedAt != nil || row.WorkspaceDeleted || row.Status != sessionstate.Running ||
		source.ChatID == "" || row.ChatID != source.ChatID || row.ChatVersion != source.ChatVersion || row.SandboxID != source.SandboxID ||
		row.CurrentConfigurationID != source.CurrentConfigurationID || row.CurrentModelID != source.CurrentModelID ||
		row.CurrentReasoningEffort != source.CurrentReasoningEffort || row.CurrentServiceTier != source.CurrentServiceTier {
		return apperr.New(http.StatusForbidden, apperr.AccessDenied, "handoff source is no longer active", nil)
	}
	return nil
}

// CreationSessionID lets an identical retry continue an unfinished checkout.
func (s *Records) CreationSessionID(ctx context.Context, key, digest string) (string, error) {
	var row conversationschema.ConversationCreationKey
	err := s.db.For(ctx).WithContext(ctx).Where("digest = ?", key).Take(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	if row.PendingDigest != nil {
		if *row.PendingDigest != digest {
			return "", creationConflict()
		}
		return "", nil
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
	db := s.db.For(ctx).WithContext(ctx)
	update := func(tx *gorm.DB) error {
		owned := ownedSessions(tx, user).Where("id = ? AND workspace_deleted = ?", id, false)
		if err := owned.Session(&gorm.Session{}).Updates(changes).Error; err != nil || patch.Title == nil {
			return err
		}
		// The session write serializes against the turn lock. Even saving
		// the same text explicitly must retire automatic naming.
		return tx.Where("session_id IN (?)", owned.Select("id")).Delete(&conversationschema.ConversationAutoTitle{}).Error
	}
	if patch.Title == nil {
		return update(db)
	}
	return db.Transaction(update)
}

// DeleteSessionRows keeps the key reserved and rolls back all deletions if
// another request has since reopened the session or begun releasing its worker.
func (s *Records) DeleteSessionRows(ctx context.Context, row *api.Session, deleteChanges func(context.Context, *gorm.DB, string) error) error {
	return s.db.For(ctx).WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		// Lock retained siblings in a stable order before deleting any of
		// them. Concurrent deletions must agree which one retires the archive.
		if row.WorkspaceDeleted {
			var siblings []conversationschema.Conversation
			if err := ownedSessions(tx, row.UserID).Clauses(clause.Locking{Strength: "UPDATE"}).Select("id").
				Where("project_id = ? AND space_id = ? AND workspace_deleted = ?", row.ProjectID, row.SpaceID, true).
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
	if messageapi.IsProjectChat(id) {
		if err := tx.Delete(&conversationschema.ConversationSender{}, "session_id = ?", id).Error; err != nil {
			return err
		}
	}
	if err := tx.Delete(&conversationschema.ConversationAutoTitle{}, "session_id = ?", id).Error; err != nil {
		return err
	}
	if err := tx.Delete(&conversationschema.ConversationMessage{}, "session_id = ?", id).Error; err != nil {
		return err
	}
	return deleteChanges(ctx, tx, id)
}
