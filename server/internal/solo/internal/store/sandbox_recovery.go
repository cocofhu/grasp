package store

import (
	"github.com/cocofhu/grasp/internal/models"
)

// SandboxKeepAlive counts the sessions keeping this resident alive.
func (s *Records) SandboxKeepAlive(id uint) (int64, error) {
	var count int64
	err := s.connection().Model(&models.SoloSession{}).Where("sandbox_id = ? AND keep_alive = ? AND status IN ?", id, true, []models.SoloStatus{models.SoloStatusStarting, models.SoloStatusRunning}).Count(&count).Error
	return count, err
}
