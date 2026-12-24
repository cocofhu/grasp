package store

import (
	"time"

	sandboxschema "github.com/cocofhu/grasp/plugins/sandbox/records/schema"
)

// ReadArchive returns the saved container output.
func (s *Records) ReadArchive(name string) (string, error) {
	var rec sandboxschema.SandboxLog
	if err := s.connection().Where("name = ?", name).First(&rec).Error; err != nil {
		return "", err
	}
	return rec.Content, nil
}

func (s *Records) SaveArchive(name, content string) error {
	rec := sandboxschema.SandboxLog{Name: name, Content: content}
	return s.connection().Where(sandboxschema.SandboxLog{Name: name}).
		Assign(map[string]any{
			"content":    rec.Content,
			"updated_at": time.Now(),
		}).FirstOrCreate(&sandboxschema.SandboxLog{}).Error
}
