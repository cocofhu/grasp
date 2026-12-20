package store

import (
	"context"

	"github.com/cocofhu/grasp/internal/models"
)

// SessionForResident reads the session used to check resident activity.
func (s *Records) SessionForResident(sandboxID uint) (models.SoloSession, error) {
	var row models.SoloSession
	err := s.connection().Where("sandbox_id = ?", sandboxID).First(&row).Error
	return row, err
}

func (s *Records) ReloadSession(row *models.SoloSession) error {
	return s.connection().First(row, "id = ?", row.ID).Error
}

func (s *Records) RunningResidentSession(id string, sandboxID uint) (models.SoloSession, error) {
	var row models.SoloSession
	err := s.connection().Where("id = ? AND sandbox_id = ? AND status = ?", id, sandboxID, models.SoloStatusRunning).First(&row).Error
	return row, err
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
func (s *Records) BindOpeningResident(ctx context.Context, row *models.SoloSession, sandboxID uint, configuration, model string) error {
	updates := appliedRoute(configuration, model, row.CurrentReasoningEffort, row.CurrentServiceTier)
	updates["sandbox_id"], updates["status"], updates["error"] = sandboxID, models.SoloStatusStarting, ""
	db := s.db.For(ctx)
	q := sessionVersion(db, row)
	if row.RunID != nil {
		q = q.Where("run_id = ?", *row.RunID)
	}
	result := q.Updates(updates)
	if row.RunID == nil || result.Error != nil || result.RowsAffected != 0 {
		return requireSessionMatch(result)
	}
	// A simultaneous workflow opener may have bound this exact reservation
	// and even reached readiness. Never reset its status or model selection.
	return requireSessionMatch(db.Select("id").
		Where("id = ? AND user_id = ? AND run_id = ? AND restarts = ? AND sandbox_id = ? AND status IN ?",
			row.ID, row.UserID, *row.RunID, row.Restarts, sandboxID,
			[]models.SoloStatus{models.SoloStatusStarting, models.SoloStatusRunning}).
		Find(&models.SoloSession{}))
}

func (s *Records) SessionsWithResidentStatus(sandboxID uint, status models.SoloStatus) []models.SoloSession {
	var rows []models.SoloSession
	s.connection().Where("sandbox_id = ? AND status = ?", sandboxID, status).Find(&rows)
	return rows
}

func (s *Records) SessionsWithResidentStatuses(sandboxID uint, statuses []models.SoloStatus) []models.SoloSession {
	var rows []models.SoloSession
	s.connection().Where("sandbox_id = ? AND status IN ?", sandboxID, statuses).Find(&rows)
	return rows
}

// StartupSessions includes restarts interrupted before admission but leaves
// initial workflow openings to OpenWorkflow.
func (s *Records) StartupSessions() []models.SoloSession {
	var rows []models.SoloSession
	s.connection().Where("status IN ? AND sandbox_id <> 0", []models.SoloStatus{models.SoloStatusStarting, models.SoloStatusRunning}).
		Or("status = ? AND sandbox_id = 0 AND restarts > 0", models.SoloStatusStarting).Find(&rows)
	return rows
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
