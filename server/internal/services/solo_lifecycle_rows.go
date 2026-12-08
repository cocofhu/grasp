package services

import (
	"time"

	"github.com/cocofhu/grasp/internal/models"
)

func (s *soloRows) markSoloStopping(id string) (bool, error) {
	result := s.db.Model(&models.SoloSession{}).Where("id = ? AND status = ?", id, models.SoloStatusRunning).
		Updates(map[string]any{"status": models.SoloStatusStopping, "error": ""})
	return result.RowsAffected != 0, result.Error
}

func (s *soloRows) markSoloStarting(id string, now time.Time) (bool, error) {
	result := s.db.Model(&models.SoloSession{}).Where("id = ? AND status = ?", id, models.SoloStatusStopped).
		Updates(map[string]any{"status": models.SoloStatusStarting, "error": "", "last_active_at": &now})
	return result.RowsAffected != 0, result.Error
}

func (s *soloRows) markSoloClosed(id string, now time.Time) {
	s.db.Model(&models.SoloSession{}).Where("id = ?", id).
		Updates(map[string]any{"status": models.SoloStatusClosed, "closed_at": &now, "error": ""})
}

func (s *soloRows) saveSoloCloseError(id, message string) {
	s.db.Model(&models.SoloSession{}).Where("id = ?", id).Update("error", message)
}

func (s *soloRows) saveSoloRestart(id string, restarts int, needsPreamble bool, now time.Time) {
	s.db.Model(&models.SoloSession{}).Where("id = ?", id).Updates(map[string]any{
		"restarts": restarts, "needs_preamble": needsPreamble, "closed_at": nil, "last_active_at": &now, "sandbox_id": 0,
	})
}

func (s *soloRows) saveSoloRestartError(id, message string) {
	s.db.Model(&models.SoloSession{}).Where("id = ?", id).
		Updates(map[string]any{"status": models.SoloStatusError, "error": message})
}
