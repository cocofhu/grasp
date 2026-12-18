package store

import (
	"context"

	"github.com/cocofhu/grasp/internal/models"
	"gorm.io/gorm"
)

// Tables lists conversation tables in production migration order.
func Tables() []any {
	return []any{&models.SoloSession{}, &models.SoloMessage{}, &models.SessionProposal{}}
}

// CreateSession saves the opening record with its folder and sandbox.
func (s *Records) CreateSession(row *models.SoloSession) error {
	return s.connection().Create(row).Error
}

func (s *Records) UpdateTitle(id, title string) error {
	return s.connection().Model(&models.SoloSession{}).Where("id = ?", id).Update("title", title).Error
}

// UpdateKeepAlive persists the user's idle-reclaim selection.
func (s *Records) UpdateKeepAlive(id string, on bool) error {
	return s.connection().Model(&models.SoloSession{}).Where("id = ?", id).Update("keep_alive", on).Error
}

// DeleteSessionRows deletes the transcript and session in the original order,
// with the caller's workspace changes cleanup between them in the same transaction.
func (s *Records) DeleteSessionRows(ctx context.Context, id string, deleteChanges func(context.Context, *gorm.DB, string) error) error {
	return s.connection().Transaction(func(tx *gorm.DB) error {
		if err := tx.Delete(&models.SessionProposal{}, "session_id = ?", id).Error; err != nil {
			return err
		}
		if err := tx.Delete(&models.SoloMessage{}, "session_id = ?", id).Error; err != nil {
			return err
		}
		if err := deleteChanges(ctx, tx, id); err != nil {
			return err
		}
		return tx.Delete(&models.SoloSession{}, "id = ?", id).Error
	})
}
