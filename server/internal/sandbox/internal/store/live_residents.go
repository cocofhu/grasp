package store

import (
	"github.com/cocofhu/grasp/internal/models"
	sandboxapi "github.com/cocofhu/grasp/internal/sandbox/api"
	"gorm.io/gorm"
)

func (s *Records) RetiringByName(name string) (*sandboxapi.Resident, error) {
	var row models.Sandbox
	if err := s.connection().Where("name = ?", name).Take(&row).Error; err != nil {
		return nil, err
	}
	resident := sandboxapi.Resident(row)
	return &resident, nil
}

func (s *Records) RunningResidents() ([]sandboxapi.Resident, error) {
	return readResidents(s.connection().Where("status = ?", models.SandboxStatusRunning))
}

func (s *Records) IdleSweepResidents() ([]sandboxapi.Resident, error) {
	return readResidents(s.connection().Where("status = ? AND cleanup_pending = ?", models.SandboxStatusRunning, false))
}

func (s *Records) StartupResidents() ([]sandboxapi.Resident, error) {
	return readResidents(s.connection())
}

func (s *Records) InteractiveResidents() ([]sandboxapi.Resident, error) {
	return readResidents(s.connection().Where("purpose <> ?", "run"))
}

func (s *Records) ForRuns(runIDs []string) ([]sandboxapi.Resident, error) {
	return readResidents(s.connection().Where("run_id IN ? AND purpose = ?", runIDs, "run"))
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

func (s *Records) SoloRecovering() ([]sandboxapi.Resident, error) {
	return readResidents(s.connection().Where("purpose = ? AND status NOT IN ?", models.SandboxPurposeSolo,
		[]string{string(models.SandboxStatusRunning), string(models.SandboxStatusCreating), string(models.SandboxStatusPulling)}))
}

func (s *Records) SoloRunning() ([]sandboxapi.Resident, error) {
	return readResidents(s.connection().Where("purpose = ? AND status = ?", models.SandboxPurposeSolo, models.SandboxStatusRunning))
}

func (s *Records) AdoptResidentName(row *sandboxapi.Resident, name string) error {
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

func (s *Records) SoloScopeBinding(runID string) (sandboxapi.MCPScopeBinding, error) {
	var row models.Sandbox
	err := s.connection().Select("id", "token", "purpose", "status", "thread_id", "profile").
		Where("run_id = ? AND purpose = ?", runID, models.SandboxPurposeSolo).
		Order("id desc").First(&row).Error
	return sandboxapi.MCPScopeBinding{
		ID: row.ID, Token: row.Token, Status: row.Status, ThreadID: row.ThreadID, Profile: row.Profile,
	}, err
}

func (s *Records) RememberRouteEndpoint(id uint, host string, port int) error {
	return s.connection().Model(&models.Sandbox{}).Where("id = ?", id).Updates(map[string]any{"host": host, "acp_port": port}).Error
}

func (s *Records) ClearRouteFingerprint(id uint) {
	_ = s.connection().Model(&models.Sandbox{}).Where("id = ?", id).Update("model_binding_fingerprint", "").Error
}
