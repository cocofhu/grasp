package store

import (
	"context"

	"github.com/cocofhu/grasp/internal/models"
)

// QueueWorkflowResidents joins the caller's transaction. The recovery sweep
// can finish cleanup even if the server stops immediately after commit.
func (s *Records) QueueWorkflowResidents(ctx context.Context, runIDs []string) ([]uint, error) {
	db := s.db.For(ctx)
	var ids []uint
	if err := db.Model(&models.Sandbox{}).Where("run_id IN ? AND purpose = ?", runIDs, models.SandboxPurposeSolo).Order("id").Pluck("id", &ids).Error; err != nil || len(ids) == 0 {
		return nil, err
	}
	return ids, db.Model(&models.Sandbox{}).Where("id IN ?", ids).Update("cleanup_pending", true).Error
}

// DeleteRunSandboxLogs removes archives even when a resident has already gone.
func (s *Records) DeleteRunSandboxLogs(ctx context.Context, runIDs []string) error {
	return s.db.For(ctx).Where("run_id IN ?", runIDs).Delete(&models.SandboxLog{}).Error
}

// DeleteRunSandboxRecords removes logs and rows that need no external cleanup.
func (s *Records) DeleteRunSandboxRecords(ctx context.Context, runID string, retained []uint) error {
	db := s.db.For(ctx)
	if err := db.Where("run_id = ?", runID).Delete(&models.SandboxLog{}).Error; err != nil {
		return err
	}
	records := db.Where("run_id = ?", runID)
	if len(retained) > 0 {
		records = records.Where("id NOT IN ?", retained)
	}
	return records.Delete(&models.Sandbox{}).Error
}
