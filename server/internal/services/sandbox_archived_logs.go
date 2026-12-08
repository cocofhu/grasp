package services

import (
	"github.com/cocofhu/grasp/internal/models"
	"gorm.io/gorm"
)

func (s *SandboxService) SandboxLogName(id uint) (string, error) {
	row, err := s.Get(id)
	if err != nil {
		return "", err
	}
	return row.Name, nil
}

func (s *SandboxService) ReadSandboxArchivedLog(name string) (string, error) {
	var rec models.SandboxLog
	if err := s.db.Where("name = ?", name).First(&rec).Error; err != nil {
		return "", gorm.ErrRecordNotFound
	}
	return rec.Content, nil
}
