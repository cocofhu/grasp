package store

import (
	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/prompts"
	"github.com/google/uuid"
	"github.com/rs/zerolog/log"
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
func (s *Records) SettleInterruptedTurn(sessionID, turnID string) bool {
	var user models.SoloMessage
	if err := s.connection().First(&user, "id = ? AND session_id = ?", turnID, sessionID).Error; err != nil {
		return false
	}
	if user.Role == models.SoloMessageRoleSystem {
		return true
	}
	var replies int64
	s.connection().Model(&models.SoloMessage{}).
		Where("session_id = ? AND role = ? AND created_at >= ?", sessionID, "assistant", user.CreatedAt).Count(&replies)
	if replies > 0 || user.Status != models.SoloMessageStatusUnset {
		return true
	}
	reply := models.SoloMessage{ID: uuid.NewString(), SessionID: sessionID, TurnID: turnID, ContextID: user.ContextID, Role: models.SoloMessageRoleAssistant,
		Status: models.SoloMessageStatusStopped, Error: prompts.Text(s.SessionLanguage(sessionID), prompts.StatusRestartStopped, nil)}
	if err := s.connection().Create(&reply).Error; err != nil {
		log.Warn().Err(err).Str("session", sessionID).Msg("solo: record interrupted turn failed")
	}
	s.connection().Model(&models.SoloMessage{}).Where("id = ?", turnID).Update("status", models.SoloMessageStatusStopped)
	return true
}
