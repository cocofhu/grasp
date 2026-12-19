package store

import (
	"gorm.io/gorm"

	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/solo/api"
)

func (s *Records) ReloadSession(row *api.Session) error {
	return s.connection().First((*models.SoloSession)(row), "id = ?", row.ID).Error
}

func (s *Records) SaveOpeningEnvironment(id string, sources map[string]string) {
	s.connection().Model(&models.SoloSession{ID: id}).Select("EnvSources").
		Updates(&models.SoloSession{EnvSources: sources})
}

func (s *Records) MarkResidentReady(id string, sandboxID uint) bool {
	result := s.connection().Model(&models.SoloSession{}).
		Where("id = ? AND sandbox_id = ? AND status = ?", id, sandboxID, models.SoloStatusStarting).
		Updates(map[string]any{"status": models.SoloStatusRunning, "error": ""})
	return result.RowsAffected > 0
}

func (s *Records) MarkResidentStartFailed(id string, sandboxID uint, message string) bool {
	result := s.connection().Model(&models.SoloSession{}).
		Where("id = ? AND sandbox_id = ? AND status IN ?", id, sandboxID,
			[]models.SoloStatus{models.SoloStatusStarting, models.SoloStatusRunning}).
		Updates(map[string]any{"status": models.SoloStatusError, "error": message})
	return result.RowsAffected > 0
}

// BindOpeningResident records the initial model and sandbox in one update before launch.
func (s *Records) BindOpeningResident(id string, sandboxID uint, configuration, model, effort, tier string) error {
	updates := appliedRoute(configuration, model, effort, tier)
	updates["sandbox_id"], updates["status"], updates["error"] = sandboxID, models.SoloStatusStarting, ""
	result := s.connection().Model(&models.SoloSession{}).Where("id = ?", id).Updates(updates)
	if result.Error == nil && result.RowsAffected == 0 {
		return gorm.ErrRecordNotFound
	}
	return result.Error
}

func (s *Records) SessionsWithResidentStatus(sandboxID uint, status models.SoloStatus) []api.Session {
	var rows []models.SoloSession
	s.connection().Where("sandbox_id = ? AND status = ?", sandboxID, status).Find(&rows)
	return sessionsFromRows(rows)
}

func (s *Records) SessionsWithResidentStatuses(sandboxID uint, statuses []models.SoloStatus) []api.Session {
	var rows []models.SoloSession
	s.connection().Where("sandbox_id = ? AND status IN ?", sandboxID, statuses).Find(&rows)
	return sessionsFromRows(rows)
}

func (s *Records) StartingOrRunningWithResident() []api.Session {
	var rows []models.SoloSession
	s.connection().Where("status IN ? AND sandbox_id <> 0", []models.SoloStatus{models.SoloStatusStarting, models.SoloStatusRunning}).Find(&rows)
	return sessionsFromRows(rows)
}

func (s *Records) MarkResidentRecovered(id string) bool {
	result := s.connection().Model(&models.SoloSession{}).Where("id = ? AND status = ?", id, models.SoloStatusStarting).
		Updates(map[string]any{"status": models.SoloStatusRunning, "error": ""})
	return result.Error == nil && result.RowsAffected > 0
}

func (s *Records) MarkResidentGone(id string, sandboxID uint, message string) bool {
	result := s.connection().Model(&models.SoloSession{}).
		Where("id = ? AND sandbox_id = ? AND status IN ?", id, sandboxID,
			[]models.SoloStatus{models.SoloStatusStarting, models.SoloStatusRunning}).
		Updates(map[string]any{"status": models.SoloStatusError, "sandbox_id": 0, "error": message})
	return result.Error == nil && result.RowsAffected != 0
}
