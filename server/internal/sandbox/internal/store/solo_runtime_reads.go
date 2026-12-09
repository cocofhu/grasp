package store

import (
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

func (s *Records) HasResident(id uint) (bool, error) {
	var count int64
	err := s.connection().Model(&models.Sandbox{}).Where("id = ?", id).Count(&count).Error
	return count != 0, err
}
