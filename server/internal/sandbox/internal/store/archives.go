package store

import (
	"time"

	"github.com/cocofhu/grasp/internal/models"
)

// ReadArchive returns the saved container output.
func (s *Records) ReadArchive(name string) (string, error) {
	var rec models.SandboxLog
	if err := s.connection().Where("name = ?", name).First(&rec).Error; err != nil {
		return "", err
	}
	return rec.Content, nil
}

func (s *Records) SaveArchive(name, content string) error {
	rec := models.SandboxLog{Name: name, Content: content}
	return s.connection().Where(models.SandboxLog{Name: name}).
		Assign(map[string]any{
			"content":    rec.Content,
			"updated_at": time.Now(),
		}).FirstOrCreate(&models.SandboxLog{}).Error
}
