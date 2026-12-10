package store

import (
	"context"

	"github.com/cocofhu/grasp/internal/models"
)

// DeleteRunSandboxRecords removes database records after a run has ended.
func (s *Records) DeleteRunSandboxRecords(ctx context.Context, runID string) error {
	db := s.db.For(ctx)
	if err := db.Where("run_id = ?", runID).Delete(&models.SandboxLog{}).Error; err != nil {
		return err
	}
	return db.Where("run_id = ?", runID).Delete(&models.Sandbox{}).Error
}
