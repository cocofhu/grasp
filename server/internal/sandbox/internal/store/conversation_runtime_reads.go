package store

import (
	"github.com/cocofhu/grasp/internal/models"
)

func (s *Records) HasResident(id uint) (bool, error) {
	var count int64
	err := s.connection().Model(&models.Sandbox{}).Where("id = ?", id).Count(&count).Error
	return count != 0, err
}
