package store

import (
	"context"
	"errors"
	"net/http"

	"gorm.io/gorm"

	"github.com/cocofhu/grasp/internal/apperr"
	"github.com/cocofhu/grasp/internal/models"
)

// Tables lists conversation tables in production migration order.
func Tables() []any {
	return []any{&models.SoloSession{}, &models.SoloCreationKey{}, &models.SoloMessage{}, &models.SessionProposal{}}
}

// CreateSession persists a session without an external request key.
func (s *Records) CreateSession(row *models.SoloSession) error {
	return s.CreateSessionWithKey(context.Background(), "", row)
}

// CreateSessionWithKey commits a fresh identity and its idempotency key together.
func (s *Records) CreateSessionWithKey(ctx context.Context, key string, row *models.SoloSession) error {
	db := s.db.For(ctx).WithContext(ctx)
	if key == "" {
		return db.Create(row).Error
	}
	return db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Create(&models.SoloCreationKey{Digest: key, SessionID: &row.ID}).Error; err != nil {
			return err
		}
		return tx.Create(row).Error
	})
}

// CreationSessionID returns an empty ID only for a previously unseen request.
func (s *Records) CreationSessionID(ctx context.Context, key string) (string, error) {
	var row models.SoloCreationKey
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

func (s *Records) UpdateTitle(id, title string) error {
	return s.connection().Model(&models.SoloSession{}).Where("id = ?", id).Update("title", title).Error
}

// UpdateKeepAlive persists the user's idle-reclaim selection.
func (s *Records) UpdateKeepAlive(id string, on bool) error {
	return s.connection().Model(&models.SoloSession{}).Where("id = ?", id).Update("keep_alive", on).Error
}

// DeleteSessionRows keeps the key reserved and rolls back all deletions if
// another request has since reopened the session or begun releasing its worker.
func (s *Records) DeleteSessionRows(ctx context.Context, row *models.SoloSession, deleteChanges func(context.Context, *gorm.DB, string) error) error {
	return s.db.For(ctx).WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		id := row.ID
		deleted := tx.Where("id = ? AND status = ? AND chat_version = ?", id, row.Status, row.ChatVersion).Delete(&models.SoloSession{})
		if deleted.Error != nil {
			return deleted.Error
		}
		if deleted.RowsAffected != 1 {
			return apperr.New(http.StatusConflict, apperr.RequestConflict, "session changed during deletion", nil)
		}
		if err := tx.Model(&models.SoloCreationKey{}).Where("session_id = ?", id).Update("session_id", nil).Error; err != nil {
			return err
		}
		if err := tx.Delete(&models.SessionProposal{}, "session_id = ?", id).Error; err != nil {
			return err
		}
		if err := tx.Delete(&models.SoloMessage{}, "session_id = ?", id).Error; err != nil {
			return err
		}
		return deleteChanges(ctx, tx, id)
	})
}
