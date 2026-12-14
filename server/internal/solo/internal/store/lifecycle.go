package store

import (
	"time"

	"gorm.io/gorm"

	"github.com/cocofhu/grasp/internal/models"
)

func (s *Records) MarkSoloStopping(id string) (bool, error) {
	result := s.connection().Model(&models.SoloSession{}).Where("id = ? AND status = ?", id, models.SoloStatusRunning).
		Updates(map[string]any{"status": models.SoloStatusStopping, "error": ""})
	return result.RowsAffected != 0, result.Error
}

func (s *Records) MarkSoloStarting(id string, now time.Time) (bool, error) {
	result := s.connection().Model(&models.SoloSession{}).Where("id = ? AND status = ?", id, models.SoloStatusStopped).
		Updates(map[string]any{"status": models.SoloStatusStarting, "error": "", "last_active_at": &now})
	return result.RowsAffected != 0, result.Error
}

func (s *Records) MarkSoloClosed(id string, now time.Time) error {
	result := s.connection().Model(&models.SoloSession{}).Where("id = ?", id).
		Updates(map[string]any{"status": models.SoloStatusClosed, "closed_at": &now, "error": ""})
	if result.Error == nil && result.RowsAffected == 0 {
		return gorm.ErrRecordNotFound
	}
	return result.Error
}

func (s *Records) SaveSoloCloseError(id, message string) {
	s.connection().Model(&models.SoloSession{}).Where("id = ?", id).Update("error", message)
}

func (s *Records) SaveSoloRestart(id string, restarts int, needsPreamble bool, now time.Time) {
	s.connection().Model(&models.SoloSession{}).Where("id = ?", id).Updates(map[string]any{
		"restarts": restarts, "needs_preamble": needsPreamble, "closed_at": nil, "last_active_at": &now, "sandbox_id": 0,
	})
}

func (s *Records) SaveSoloRestartError(id, message string) {
	s.connection().Model(&models.SoloSession{}).Where("id = ?", id).
		Updates(map[string]any{"status": models.SoloStatusError, "error": message})
}

func (s *Records) RecordStopFailure(id string, status models.SoloStatus, message string) {
	s.connection().Model(&models.SoloSession{}).Where("id = ? AND status = ?", id, models.SoloStatusStopping).
		Updates(map[string]any{"status": status, "error": message})
}

func (s *Records) CompleteStop(id string) {
	s.connection().Model(&models.SoloSession{}).Where("id = ? AND status IN ?", id,
		[]models.SoloStatus{models.SoloStatusRunning, models.SoloStatusStopping, models.SoloStatusStopped}).
		Updates(map[string]any{"status": models.SoloStatusStopped, "error": ""})
}

func (s *Records) CompleteResume(id string, rebuildContext bool) {
	updates := map[string]any{"status": models.SoloStatusRunning, "error": ""}
	if rebuildContext {
		updates["resume_context_pending"] = true
	}
	s.connection().Model(&models.SoloSession{}).Where("id = ? AND status IN ?", id, []models.SoloStatus{models.SoloStatusStarting, models.SoloStatusRunning}).
		Updates(updates)
}

func (s *Records) RecordResumeFailure(id, message string) {
	s.connection().Model(&models.SoloSession{}).Where("id = ? AND status = ?", id, models.SoloStatusStarting).
		Updates(map[string]any{"status": models.SoloStatusStopped, "error": message})
}
