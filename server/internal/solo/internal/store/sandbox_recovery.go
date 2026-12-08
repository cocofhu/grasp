package store

import "github.com/cocofhu/grasp/internal/models"

// CompleteSandboxStop finishes the session side of a manual stop after release.
func (s *Records) CompleteSandboxStop(id uint) bool {
	result := s.db.Model(&models.SoloSession{}).Where("sandbox_id = ? AND status = ?", id, models.SoloStatusStopping).
		Updates(map[string]any{"status": models.SoloStatusStopped, "error": ""})
	return result.Error == nil && result.RowsAffected > 0
}

// SandboxStopPending reports whether a session still needs its resident released.
func (s *Records) SandboxStopPending(id uint) bool {
	var session models.SoloSession
	return s.db.Where("sandbox_id = ? AND status = ?", id, models.SoloStatusStopping).First(&session).Error == nil
}

// ReconcileSandboxStatus repairs the session side of an interrupted resident transition.
func (s *Records) ReconcileSandboxStatus(id uint, status models.SoloStatus) {
	s.db.Model(&models.SoloSession{}).Where("sandbox_id = ? AND status IN ?", id,
		[]models.SoloStatus{models.SoloStatusStarting, models.SoloStatusStopping}).Update("status", status)
}

// SandboxKeepAlive counts the sessions keeping this resident alive.
func (s *Records) SandboxKeepAlive(id uint) (int64, error) {
	var count int64
	err := s.db.Model(&models.SoloSession{}).Where("sandbox_id = ? AND keep_alive = ?", id, true).Count(&count).Error
	return count, err
}
