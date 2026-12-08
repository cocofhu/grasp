package store

import (
	"time"

	"github.com/cocofhu/grasp/internal/models"
)

func (s *Records) MarkSoloStopping(id string) (bool, error) {
	result := s.db.Model(&models.SoloSession{}).Where("id = ? AND status = ?", id, models.SoloStatusRunning).
		Updates(map[string]any{"status": models.SoloStatusStopping, "error": ""})
	return result.RowsAffected != 0, result.Error
}

func (s *Records) MarkSoloStarting(id string, now time.Time) (bool, error) {
	result := s.db.Model(&models.SoloSession{}).Where("id = ? AND status = ?", id, models.SoloStatusStopped).
		Updates(map[string]any{"status": models.SoloStatusStarting, "error": "", "last_active_at": &now})
	return result.RowsAffected != 0, result.Error
}

func (s *Records) MarkSoloClosed(id string, now time.Time) {
	s.db.Model(&models.SoloSession{}).Where("id = ?", id).
		Updates(map[string]any{"status": models.SoloStatusClosed, "closed_at": &now, "error": ""})
}

func (s *Records) SaveSoloCloseError(id, message string) {
	s.db.Model(&models.SoloSession{}).Where("id = ?", id).Update("error", message)
}

func (s *Records) SaveSoloRestart(id string, restarts int, needsPreamble bool, now time.Time) {
	s.db.Model(&models.SoloSession{}).Where("id = ?", id).Updates(map[string]any{
		"restarts": restarts, "needs_preamble": needsPreamble, "closed_at": nil, "last_active_at": &now, "sandbox_id": 0,
	})
}

func (s *Records) SaveSoloRestartError(id, message string) {
	s.db.Model(&models.SoloSession{}).Where("id = ?", id).
		Updates(map[string]any{"status": models.SoloStatusError, "error": message})
}
