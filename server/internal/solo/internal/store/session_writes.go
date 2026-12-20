package store

import (
	"context"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/cocofhu/grasp/internal/models"
)

// Tables lists the two Solo tables in production migration order.
func Tables() []any { return []any{&models.SoloSession{}, &models.SoloMessage{}} }

// CreateSession saves the opening record before a sandbox is assigned.
func (s *Records) CreateSession(row *models.SoloSession) error {
	return s.connection().Create(row).Error
}

// RemoveFailedStart removes the opening record when sandbox admission fails.
func (s *Records) RemoveFailedStart(row *models.SoloSession) {
	sessionVersion(s.connection(), row).Delete(&models.SoloSession{})
}

// UpdateTitle persists the validated title for the owned session.
func (s *Records) UpdateTitle(id, title string) error {
	return s.connection().Model(&models.SoloSession{}).Where("id = ?", id).Update("title", title).Error
}

// UpdateKeepAlive persists the user's idle-reclaim selection.
func (s *Records) UpdateKeepAlive(id string, on bool) error {
	return s.connection().Model(&models.SoloSession{}).Where("id = ?", id).Update("keep_alive", on).Error
}

// DeleteWorkflowSessions only follows the durable run association. Personal
// sessions have no RunID, even when they share the workflow owner's account.
func (s *Records) DeleteWorkflowSessions(ctx context.Context, runIDs []string, deleteChanges func(context.Context, *gorm.DB, string) error) error {
	db := s.db.For(ctx)
	var ids []string
	if err := db.Model(&models.SoloSession{}).Where("run_id IN ?", runIDs).Order("id").Pluck("id", &ids).Error; err != nil || len(ids) == 0 {
		return err
	}
	for _, id := range ids {
		if err := deleteChanges(ctx, db, id); err != nil {
			return err
		}
	}
	if err := db.Where("session_id IN ?", ids).Delete(&models.SoloMessage{}).Error; err != nil {
		return err
	}
	return db.Where("id IN ?", ids).Delete(&models.SoloSession{}).Error
}

// DeleteSessionRows rechecks the owner and binding after gateway cleanup and
// holds the session lock through transcript and workspace deletion.
func (s *Records) DeleteSessionRows(ctx context.Context, row *models.SoloSession, deleteChanges func(context.Context, *gorm.DB, string) error) error {
	return s.db.For(ctx).Transaction(func(tx *gorm.DB) error {
		locked := sessionVersion(tx, row).Clauses(clause.Locking{Strength: "UPDATE"}).
			Select("id").Find(&models.SoloSession{})
		if err := requireSessionMatch(locked); err != nil {
			return err
		}
		if err := tx.Delete(&models.SoloMessage{}, "session_id = ?", row.ID).Error; err != nil {
			return err
		}
		if err := deleteChanges(ctx, tx, row.ID); err != nil {
			return err
		}
		return requireSessionMatch(sessionVersion(tx, row).Delete(&models.SoloSession{}))
	})
}
