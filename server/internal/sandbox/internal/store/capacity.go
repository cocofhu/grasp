package store

import (
	"fmt"
	"time"

	"github.com/cocofhu/grasp/internal/models"
)

// Occupied counts compute slots that have not been released by the provider.
func (s *Records) Occupied() (int64, error) {
	var used int64
	err := s.connection().Model(&models.Sandbox{}).Where("status <> ?", models.SandboxStatusStopped).Count(&used).Error
	return used, err
}

func (s *Records) Insert(row *models.Sandbox) error { return s.connection().Create(row).Error }

func (s *Records) ReserveRecovery(id uint) error {
	result := s.connection().Model(&models.Sandbox{}).Where("id = ? AND status = ?", id, models.SandboxStatusStopped).
		Updates(map[string]any{"status": models.SandboxStatusResuming, "updated_at": time.Now()})
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected != 1 {
		return fmt.Errorf("sandbox changed while reserving recovery capacity")
	}
	return nil
}

func (s *Records) ReleaseRecovery(id uint) error {
	return s.connection().Model(&models.Sandbox{}).Where("id = ? AND status = ?", id, models.SandboxStatusResuming).
		Update("status", models.SandboxStatusStopped).Error
}
