package store

import (
	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/cocofhu/grasp/internal/models"
	sandboxapi "github.com/cocofhu/grasp/internal/sandbox/api"
	sandboxrecord "github.com/cocofhu/grasp/internal/sandbox/record"
)

func (s *Records) RunningResidents() ([]sandboxrecord.Resident, error) {
	return readResidents(s.connection().Where("status = ?", models.SandboxStatusRunning))
}

func (s *Records) IdleSweepResidents() ([]sandboxrecord.Resident, error) {
	return readResidents(s.connection().Where("status = ? AND cleanup_pending = ?", models.SandboxStatusRunning, false))
}

func (s *Records) StartupResidents() ([]sandboxrecord.Resident, error) {
	return readResidents(s.connection())
}

func (s *Records) InteractiveResidents() ([]sandboxrecord.Resident, error) {
	return readResidents(s.connection().Where("purpose <> ?", "run"))
}

func (s *Records) ForRuns(runIDs []string) ([]sandboxrecord.Resident, error) {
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

func (s *Records) SoloRecovering() ([]sandboxrecord.Resident, error) {
	return readResidents(s.connection().Where("purpose = ? AND (status NOT IN ? OR recovery_phase IN ?)", models.SandboxPurposeSolo,
		[]models.SandboxStatus{models.SandboxStatusRunning, models.SandboxStatusCreating, models.SandboxStatusPulling},
		[]models.SandboxRecoveryPhase{models.SandboxRecoveryPhasePreparing, models.SandboxRecoveryPhaseLaunching, models.SandboxRecoveryPhaseAdopted}))
}

func (s *Records) SoloRunning() ([]sandboxrecord.Resident, error) {
	return readResidents(s.connection().Where("purpose = ? AND status = ?", models.SandboxPurposeSolo, models.SandboxStatusRunning))
}

// AdoptResidentName saves the gateway ID before probing it. Keep the resident
// discoverable until a status write commits, even if the database goes away.
func (s *Records) AdoptResidentName(row *sandboxrecord.Resident, name string) error {
	result := s.connection().Model(&models.Sandbox{}).
		Where("id = ? AND name = ? AND cleanup_pending = ?", row.ID, row.Name, false).
		Where("COALESCE(recovery_phase, ?) = ?", models.SandboxRecoveryPhaseUnset, row.RecoveryPhase).
		Updates(map[string]any{"name": name, "recovery_phase": models.SandboxRecoveryPhaseAdopted})
	if result.Error == nil && result.RowsAffected == 0 {
		return gorm.ErrRecordNotFound
	}
	return result.Error
}

// An error status is itself eligible for periodic recovery. Other phases
// carry independent save or release intent and must survive these writes.
func finishAdoption() clause.Expr {
	return gorm.Expr("CASE WHEN recovery_phase = ? THEN ? ELSE recovery_phase END",
		models.SandboxRecoveryPhaseAdopted, models.SandboxRecoveryPhaseUnset)
}

func (s *Records) RecordSoloRecovered(id uint, endpoint sandboxapi.ResidentEndpoint) error {
	return s.connection().Model(&models.Sandbox{}).Where("id = ?", id).Updates(map[string]any{
		"status": models.SandboxStatusRunning, "error": "", "recovery_phase": finishAdoption(),
		"host": endpoint.Host, "acp_port": endpoint.ACPPort, "code_server_port": endpoint.CodeServerPort,
	}).Error
}

func (s *Records) RecordSoloRecoveryFailure(id uint, message string) {
	s.connection().Model(&models.Sandbox{}).Where("id = ?", id).Updates(map[string]any{
		// A user-facing error must preserve durable recovery intent and released quota.
		"status": gorm.Expr("CASE WHEN status IN ? OR cleanup_pending = ? THEN status ELSE ? END",
			[]string{"saving", "resuming", "stopped", "deleting"}, true, "error"),
		"error": message, "recovery_phase": finishAdoption(),
	})
}

func (s *Records) RecordBridgePending(id uint, message string) {
	s.connection().Model(&models.Sandbox{}).Where("id = ?", id).Update("error", message)
}

func (s *Records) SoloScopeBinding(runID string) (sandboxrecord.MCPScopeBinding, error) {
	var row models.Sandbox
	err := s.connection().Select("id", "token", "purpose", "status", "thread_id", "profile").
		Where("run_id = ? AND purpose = ?", runID, models.SandboxPurposeSolo).
		Order("id desc").First(&row).Error
	return sandboxrecord.MCPScopeBinding{
		ID: row.ID, Token: row.Token, Status: row.Status, ThreadID: row.ThreadID, Profile: row.Profile,
	}, err
}

func (s *Records) RememberRouteEndpoint(id uint, host string, port int) error {
	return s.connection().Model(&models.Sandbox{}).Where("id = ?", id).Updates(map[string]any{"host": host, "acp_port": port}).Error
}

func (s *Records) ClearRouteFingerprint(id uint) {
	_ = s.connection().Model(&models.Sandbox{}).Where("id = ?", id).Update("model_binding_fingerprint", "").Error
}
