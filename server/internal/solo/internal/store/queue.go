package store

import (
	"errors"

	"github.com/google/uuid"
	"gorm.io/gorm"

	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/prompts"
)

func (s *Records) SessionsUsingSandbox(sandboxID uint) []string {
	var sessions []models.SoloSession
	s.connection().Where("sandbox_id = ?", sandboxID).Find(&sessions)
	ids := make([]string, 0, len(sessions))
	for _, session := range sessions {
		ids = append(ids, session.ID)
	}
	return ids
}

// SettleInterruptedTurn closes a turn the restart cut off. It reports false
// when the turn never reached the transcript, so it can simply run again.
func (s *Records) SettleInterruptedTurn(sessionID, turnID string) (bool, error) {
	var user models.SoloMessage
	db := s.connection()
	if err := db.First(&user, "id = ? AND session_id = ?", turnID, sessionID).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return false, nil
		}
		return false, err
	}
	if user.Role == models.SoloMessageRoleSystem || user.Status != models.SoloMessageStatusUnset {
		return true, nil
	}
	var replies int64
	err := db.Model(&models.SoloMessage{}).
		Where("session_id = ? AND role = ? AND (turn_id = ? OR ((turn_id = '' OR turn_id IS NULL) AND created_at >= ?))", sessionID, models.SoloMessageRoleAssistant, turnID, user.CreatedAt).Count(&replies).Error
	if err != nil || replies > 0 {
		return true, err
	}
	reply := models.SoloMessage{ID: uuid.NewString(), SessionID: sessionID, TurnID: turnID, ContextID: user.ContextID, Role: models.SoloMessageRoleAssistant,
		Status: models.SoloMessageStatusStopped, Error: prompts.Text(s.SessionLanguage(sessionID), prompts.StatusRestartStopped, nil)}
	return true, db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Create(&reply).Error; err != nil {
			return err
		}
		return tx.Model(&models.SoloMessage{}).Where("id = ? AND session_id = ?", turnID, sessionID).Update("status", models.SoloMessageStatusStopped).Error
	})
}
