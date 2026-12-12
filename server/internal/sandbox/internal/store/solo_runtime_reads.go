package store

import (
	"context"
	"errors"

	"gorm.io/gorm"

	"github.com/cocofhu/grasp/internal/models"
	sandboxrecord "github.com/cocofhu/grasp/internal/sandbox/record"
)

func (s *Records) SoloResidentResource(sandboxID uint, threadID string) (sandboxrecord.Resident, error) {
	var row models.Sandbox
	err := s.connection().First(&row, "id = ? AND thread_id = ? AND purpose = ?", sandboxID, threadID, models.SandboxPurposeSolo).Error
	return sandboxrecord.Resident(row), err
}

func (s *Records) RunningSoloResidentForRun(runID string) (sandboxrecord.Resident, error) {
	var row models.Sandbox
	err := s.connection().Where("run_id = ? AND purpose = ? AND status = ?", runID, models.SandboxPurposeSolo, models.SandboxStatusRunning).
		First(&row).Error
	return sandboxrecord.Resident(row), err
}

// WorkflowResident finds the reservation by its owner after the gateway has
// replaced the launch name. Rows pending removal are no longer reservations.
func (s *Records) WorkflowResident(ctx context.Context, runID, sessionID string) (*sandboxrecord.Resident, error) {
	var row models.Sandbox
	err := s.db.For(ctx).Where("run_id = ? AND thread_id = ? AND purpose = ? AND cleanup_pending = ?",
		runID, sessionID, models.SandboxPurposeSolo, false).Order("id desc").Take(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	resident := sandboxrecord.Resident(row)
	return &resident, nil
}

func (s *Records) HasResident(id uint) (bool, error) {
	var count int64
	err := s.connection().Model(&models.Sandbox{}).Where("id = ?", id).Count(&count).Error
	return count != 0, err
}
