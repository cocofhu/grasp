package store

import (
	"github.com/cocofhu/grasp/internal/models"
	sandboxapi "github.com/cocofhu/grasp/internal/sandbox/api"
	sandboxrecord "github.com/cocofhu/grasp/internal/sandbox/record"
	"gorm.io/gorm"
)

func (s *Records) RunningResidents() ([]sandboxrecord.Resident, error) {
	return readResidents(s.connection().Where("folder_id IS NOT NULL AND status = ?", models.SandboxStatusRunning))
}

func (s *Records) IdleSweepResidents() ([]sandboxrecord.Resident, error) {
	return readResidents(s.connection().Where("folder_id IS NOT NULL AND status = ? AND cleanup_pending = ?", models.SandboxStatusRunning, false))
}

func (s *Records) StartupResidents() ([]sandboxrecord.Resident, error) {
	return readResidents(s.connection().Where("folder_id IS NOT NULL"))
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
	return readResidents(s.connection().Where("folder_id IS NOT NULL AND purpose = ? AND status NOT IN ?", models.SandboxPurposeSolo,
		[]string{string(models.SandboxStatusRunning), string(models.SandboxStatusCreating), string(models.SandboxStatusPulling)}))
}

func (s *Records) SoloRunning() ([]sandboxrecord.Resident, error) {
	return readResidents(s.connection().Where("folder_id IS NOT NULL AND purpose = ? AND status = ?", models.SandboxPurposeSolo, models.SandboxStatusRunning))
}

func (s *Records) AdoptResidentName(row *sandboxrecord.Resident, name string) error {
	return s.connection().Model((*models.Sandbox)(row)).Update("name", name).Error
}

func (s *Records) RecordSoloRecovered(id uint, endpoint sandboxapi.ResidentEndpoint) error {
	return s.connection().Model(&models.Sandbox{}).Where("id = ?", id).Updates(map[string]any{
		"status": models.SandboxStatusRunning, "error": "",
		"host": endpoint.Host, "acp_port": endpoint.ACPPort, "code_server_port": endpoint.CodeServerPort,
	}).Error
}

func (s *Records) RecordSoloRecoveryFailure(id uint, message string) {
	s.connection().Model(&models.Sandbox{}).Where("id = ?", id).Updates(map[string]any{
		// A user-facing error must preserve durable recovery intent and released quota.
		"status": gorm.Expr("CASE WHEN status IN ? OR cleanup_pending = ? THEN status ELSE ? END",
			[]string{"saving", "resuming", "stopped", "deleting"}, true, "error"),
		"error": message,
	})
}

func (s *Records) RecordBridgePending(id uint, message string) {
	s.connection().Model(&models.Sandbox{}).Where("id = ?", id).Update("error", message)
}
