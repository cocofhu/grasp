package services

import (
	"context"
	"time"

	"github.com/cocofhu/grasp/internal/models"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type soloContextChange struct {
	turnID     string
	text       string
	pending    string
	newContext bool
}

// writeContextChange persists the next native restart and transcript marker together.
func (s *SoloService) writeContextChange(ctx context.Context, sessionID string, change soloContextChange, started time.Time) error {
	return s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var row models.SoloSession
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Select("context_id").
			Where("id = ? AND status IN ?", sessionID, []models.SoloStatus{models.SoloStatusStarting, models.SoloStatusRunning}).Take(&row).Error; err != nil {
			return err
		}
		updates := map[string]any{"context_reset_pending": change.pending, "last_active_at": &started}
		status := models.SoloMessageStatusContextCompact
		if change.newContext {
			status = models.SoloMessageStatusContextNew
			row.ContextID = change.turnID
			updates["context_id"] = row.ContextID
		}
		if err := tx.Model(&models.SoloSession{}).Where("id = ?", sessionID).Updates(updates).Error; err != nil {
			return err
		}
		return tx.Create(&models.SoloMessage{
			ID: change.turnID, TurnID: change.turnID, SessionID: sessionID, ContextID: row.ContextID, Role: models.SoloMessageRoleSystem,
			Content: change.text, Status: status,
		}).Error
	})
}
