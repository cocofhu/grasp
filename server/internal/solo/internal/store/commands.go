package store

import (
	"context"
	"time"

	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/solo/api"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// WriteContextChange persists the next native restart and transcript marker together.
func (s *Records) WriteContextChange(ctx context.Context, sessionID string, change api.ContextChange, started time.Time) error {
	return s.connection().WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var row models.SoloSession
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Select("context_id", "status", "last_active_at").
			Where("id = ? AND status IN ?", sessionID, []models.SoloStatus{models.SoloStatusStarting, models.SoloStatusRunning}).Take(&row).Error; err != nil {
			return err
		}
		updates := map[string]any{"context_reset_pending": change.Pending}
		if row.Status == models.SoloStatusRunning && (row.LastActiveAt == nil || row.LastActiveAt.Before(started)) {
			updates["last_active_at"] = &started
		}
		status := models.SoloMessageStatusContextCompact
		if change.NewContext {
			status = models.SoloMessageStatusContextNew
			row.ContextID = change.TurnID
			updates["context_id"] = row.ContextID
		}
		if err := tx.Model(&models.SoloSession{}).Where("id = ?", sessionID).Updates(updates).Error; err != nil {
			return err
		}
		return tx.Create(&models.SoloMessage{
			ID: change.TurnID, TurnID: change.TurnID, SessionID: sessionID, ContextID: row.ContextID, Role: models.SoloMessageRoleSystem,
			Content: change.Text, Status: status,
		}).Error
	})
}
