package services

import (
	"context"

	"github.com/cocofhu/grasp/internal/models"
	"gorm.io/gorm"
)

// SandboxLogByID returns the container logs for a sandbox by its record id,
// preferring live logs (including successful empty reads) and falling back to
// the archived snapshot. Live read failures are propagated.
func (s *SandboxService) SandboxLogByID(ctx context.Context, id uint) (content string, live bool, err error) {
	row, err := s.Get(id)
	if err != nil {
		return "", false, err
	}
	if s.mgr.Status(ctx, row.Name) == string(models.SandboxObservationRunning) {
		out, lerr := s.mgr.Logs(ctx, row.Name, 5000)
		if lerr != nil {
			return "", false, lerr
		}
		return out, true, nil
	}
	var rec models.SandboxLog
	if e := s.db.Where("name = ?", row.Name).First(&rec).Error; e != nil {
		return "", false, gorm.ErrRecordNotFound
	}
	return rec.Content, false, nil
}
