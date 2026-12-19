package store

import (
	"context"

	"github.com/cocofhu/grasp/internal/models"
	sandboxapi "github.com/cocofhu/grasp/internal/sandbox/api"
	sandboxrecord "github.com/cocofhu/grasp/internal/sandbox/record"
)

func (s *Records) RunningResidents() ([]sandboxrecord.Resident, error) {
	return readResidents(s.connection().Where("project_id IS NOT NULL AND status = ?", models.SandboxStatusRunning))
}

func (s *Records) IdleSweepResidents() ([]sandboxrecord.Resident, error) {
	return readResidents(s.connection().Where("project_id IS NOT NULL AND status = ? AND cleanup_pending = ?", models.SandboxStatusRunning, false))
}

func (s *Records) StartupResidents() ([]sandboxrecord.Resident, error) {
	return readResidents(s.connection().Where("project_id IS NOT NULL"))
}

func (s *Records) UpdatePulling(id uint) error {
	return s.connection().Model(&models.Sandbox{}).Where("id = ? AND status IN ?", id,
		[]string{string(models.SandboxStatusCreating), string(models.SandboxStatusPulling)}).
		Updates(map[string]any{"status": models.SandboxStatusPulling}).Error
}

func (s *Records) UpdateCreating(id uint) error {
	return s.connection().Model(&models.Sandbox{}).Where("id = ? AND status = ?", id, models.SandboxStatusPulling).
		Updates(map[string]any{"status": models.SandboxStatusCreating}).Error
}

func (s *Records) RecordCleanupFailure(id uint, message string, workloadReleased bool) error {
	updates := map[string]any{"error": message}
	if workloadReleased {
		updates["status"] = models.SandboxStatusStopped
	}
	return s.connection().Model(&models.Sandbox{}).Where("id = ?", id).Updates(updates).Error
}

func (s *Records) SoloRecovering() ([]sandboxrecord.Resident, error) {
	return readResidents(s.connection().Where("project_id IS NOT NULL AND purpose = ? AND start_state = ? AND status NOT IN ?", models.SandboxPurposeSolo, models.SandboxStartNormal,
		[]string{string(models.SandboxStatusRunning), string(models.SandboxStatusCreating), string(models.SandboxStatusPulling)}))
}

func (s *Records) SoloRunning() ([]sandboxrecord.Resident, error) {
	return readResidents(s.connection().Where("project_id IS NOT NULL AND purpose = ? AND status = ?", models.SandboxPurposeSolo, models.SandboxStatusRunning))
}

func (s *Records) PendingStarts() ([]sandboxrecord.Resident, error) {
	return readResidents(s.db.For(context.Background()).Where("project_id IS NOT NULL AND start_state = ? AND cleanup_pending = ?", models.SandboxStartChecking, false))
}

func (s *Records) RecordSoloRecovered(id uint, name string, endpoint sandboxapi.ResidentEndpoint) error {
	return s.db.For(context.Background()).Model(&models.Sandbox{}).Where("id = ? AND status = ? AND cleanup_pending = ?", id, models.SandboxStatusRunning, false).Updates(map[string]any{
		"error": "", "name": name,
		"host": endpoint.Host, "acp_port": endpoint.ACPPort, "code_server_port": endpoint.CodeServerPort,
	}).Error
}

func (s *Records) RecordSoloRecoveryFailure(id uint, message string) error {
	return s.db.For(context.Background()).Model(&models.Sandbox{}).Where("id = ? AND status = ? AND cleanup_pending = ?", id, models.SandboxStatusRunning, false).Updates(map[string]any{
		"status": models.SandboxStatusError, "error": message,
	}).Error
}

func (s *Records) RecordBridgePending(id uint, message string) {
	s.connection().Model(&models.Sandbox{}).Where("id = ?", id).Update("error", message)
}
