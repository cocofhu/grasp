package services

import (
	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/prompts"
	"github.com/google/uuid"
	"github.com/rs/zerolog/log"
)

func (s *SoloService) sessionsUsingSandbox(sandboxID uint) []string {
	var sessions []models.SoloSession
	s.db.Where("sandbox_id = ?", sandboxID).Find(&sessions)
	ids := make([]string, 0, len(sessions))
	for _, session := range sessions {
		ids = append(ids, session.ID)
	}
	return ids
}

// settleInterruptedTurn closes a turn the restart cut off. It reports false
// when the turn never reached the transcript, so it can simply run again.
func (s *SoloService) settleInterruptedTurn(sessionID, turnID string) bool {
	var user models.SoloMessage
	if err := s.db.First(&user, "id = ? AND session_id = ?", turnID, sessionID).Error; err != nil {
		return false
	}
	if user.Role == models.SoloMessageRoleSystem {
		return true
	}
	var replies int64
	s.db.Model(&models.SoloMessage{}).
		Where("session_id = ? AND role = ? AND created_at >= ?", sessionID, "assistant", user.CreatedAt).Count(&replies)
	if replies > 0 || user.Status != models.SoloMessageStatusUnset {
		return true
	}
	reply := models.SoloMessage{ID: uuid.NewString(), SessionID: sessionID, TurnID: turnID, ContextID: user.ContextID, Role: models.SoloMessageRoleAssistant,
		Status: models.SoloMessageStatusStopped, Error: prompts.Text(s.sessionLanguage(sessionID), prompts.StatusRestartStopped, nil)}
	if err := s.db.Create(&reply).Error; err != nil {
		log.Warn().Err(err).Str("session", sessionID).Msg("solo: record interrupted turn failed")
	}
	s.db.Model(&models.SoloMessage{}).Where("id = ?", turnID).Update("status", models.SoloMessageStatusStopped)
	return true
}
