package store

import (
	"context"

	"gorm.io/gorm"

	"github.com/cocofhu/grasp/internal/models"
	sandboxapi "github.com/cocofhu/grasp/internal/sandbox/api"
	sandboxrecord "github.com/cocofhu/grasp/internal/sandbox/api/record"
	sandboxschema "github.com/cocofhu/grasp/internal/sandbox/schema"
)

// SQL comparisons also exclude an unbound (NULL) project ID.
const projectBinding = "project_id <> '' AND project_owner <> ''"

func (s *Records) RunningResidents() ([]sandboxrecord.Resident, error) {
	return readResidents(s.connection().Where(projectBinding).Where("status = ?", models.SandboxStatusRunning))
}

func (s *Records) IdleSweepResidents() ([]sandboxrecord.Resident, error) {
	return readResidents(s.connection().Where(projectBinding).Where("status = ? AND cleanup_pending = ?", models.SandboxStatusRunning, false))
}

func (s *Records) StartupResidents() ([]sandboxrecord.Resident, error) {
	return readResidents(s.connection().Where(projectBinding))
}

func (s *Records) UpdatePulling(id uint) error {
	return s.connection().Model(&sandboxschema.Sandbox{}).Where("id = ? AND status IN ?", id,
		[]string{string(models.SandboxStatusCreating), string(models.SandboxStatusPulling)}).
		Updates(map[string]any{"status": models.SandboxStatusPulling}).Error
}

func (s *Records) UpdateCreating(id uint) error {
	return s.connection().Model(&sandboxschema.Sandbox{}).Where("id = ? AND status = ?", id, models.SandboxStatusPulling).
		Updates(map[string]any{"status": models.SandboxStatusCreating}).Error
}

func (s *Records) RecordCleanupFailure(id uint, message string, workloadReleased bool) error {
	updates := map[string]any{"error": message}
	if workloadReleased {
		updates["status"] = models.SandboxStatusStopped
	}
	return s.connection().Model(&sandboxschema.Sandbox{}).Where("id = ?", id).Updates(updates).Error
}

func (s *Records) RecoveringResidents() ([]sandboxrecord.Resident, error) {
	return readResidents(s.connection().Where(projectBinding).Where("start_state = ? AND status NOT IN ?", models.SandboxStartNormal,
		[]string{string(models.SandboxStatusRunning), string(models.SandboxStatusCreating), string(models.SandboxStatusPulling)}))
}

func (s *Records) PendingStarts() ([]sandboxrecord.Resident, error) {
	return readResidents(s.db.For(context.Background()).Where(projectBinding).Where("start_state = ? AND cleanup_pending = ?", models.SandboxStartChecking, false))
}

// A guest can be replaced or enter recovery while a startup probe is in flight.
// Only publish the result if the allocation still matches that observation.
func (s *Records) runningAllocation(id uint, observed string) *gorm.DB {
	return s.connection().Model(&sandboxschema.Sandbox{}).Where(projectBinding).
		Where("id = ? AND name = ? AND status = ? AND cleanup_pending = ?", id, observed, models.SandboxStatusRunning, false).
		Where("start_state = ? AND recovery_phase = ?", models.SandboxStartNormal, models.SandboxRecoveryPhaseUnset)
}

func (s *Records) ReconnectResident(id uint, observed, name string, endpoint sandboxapi.ResidentEndpoint) (bool, error) {
	result := s.runningAllocation(id, observed).Updates(map[string]any{
		"error": "", "name": name, "host": endpoint.Host, "acp_port": endpoint.ACPPort, "code_server_port": endpoint.CodeServerPort,
	})
	return result.RowsAffected == 1, result.Error
}

func (s *Records) FailReconnect(id uint, observed, message string) (bool, error) {
	result := s.runningAllocation(id, observed).Updates(map[string]any{"status": models.SandboxStatusError, "error": message})
	return result.RowsAffected == 1, result.Error
}

func (s *Records) RecordBridgePending(id uint, message string) {
	s.connection().Model(&sandboxschema.Sandbox{}).Where("id = ?", id).Update("error", message)
}
