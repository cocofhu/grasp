package store

import (
	"gorm.io/gorm"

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

func (s *Records) SoloRecovering(starting []uint) ([]sandboxrecord.Resident, error) {
	return readResidents(s.connection().Where("purpose = ? AND (status <> ? OR id IN ? OR recovery_phase IN ?)", models.SandboxPurposeSolo,
		models.SandboxStatusRunning, starting,
		[]models.SandboxRecoveryPhase{models.SandboxRecoveryPhasePreparing, models.SandboxRecoveryPhaseLaunching, models.SandboxRecoveryPhaseAdopted}))
}

func (s *Records) SoloRunning() ([]sandboxrecord.Resident, error) {
	return readResidents(s.connection().Where("purpose = ? AND status = ?", models.SandboxPurposeSolo, models.SandboxStatusRunning))
}

// An observation may outlive a launch, a stop or cancellation on another
// server. Apply both success and failure only to the observed resident.
func (s *Records) soloObservation(row *sandboxrecord.Resident) *gorm.DB {
	return s.connection().Model(&models.Sandbox{}).
		Where("id = ? AND name = ? AND purpose = ? AND status = ? AND cleanup_pending = ?",
			row.ID, row.Name, models.SandboxPurposeSolo, row.Status, false).
		Where("COALESCE(recovery_phase, ?) = ?", models.SandboxRecoveryPhaseUnset, row.RecoveryPhase)
}

// AdoptResidentName saves the gateway ID before probing it. Keep the resident
// discoverable until a status write commits, even if the database goes away.
func (s *Records) AdoptResidentName(row *sandboxrecord.Resident, name string) error {
	result := s.soloObservation(row).Updates(map[string]any{"name": name, "recovery_phase": models.SandboxRecoveryPhaseAdopted})
	if result.Error == nil && result.RowsAffected == 0 {
		return gorm.ErrRecordNotFound
	}
	return result.Error
}

// A second restore can reach the same status and phase while an older
// bridge probe is still blocked. Compare the read made after restoration.
func (s *Records) bridgeObservation(row *sandboxrecord.Resident, resumed bool) *gorm.DB {
	q := s.soloObservation(row)
	if resumed {
		q = q.Where("updated_at = ?", row.UpdatedAt)
	}
	return q
}

func (s *Records) RecordSoloRecovered(row *sandboxrecord.Resident, endpoint sandboxapi.ResidentEndpoint, resumed bool) error {
	phase := row.RecoveryPhase
	if phase == models.SandboxRecoveryPhaseAdopted || phase == models.SandboxRecoveryPhaseLaunching {
		phase = models.SandboxRecoveryPhaseUnset
	}
	// A saved guest can be running before reconnect finishes. Keep evidence
	// of completion until the next save replaces it with its own phase.
	if resumed && phase == models.SandboxRecoveryPhaseUnset && (row.RecoveryKind != models.SandboxRecoveryKindUnset || len(row.RecoveryPoints) != 0) {
		phase = models.SandboxRecoveryPhaseResumed
	}
	result := s.bridgeObservation(row, resumed).Updates(map[string]any{
		"status": models.SandboxStatusRunning, "error": "", "recovery_phase": phase,
		"host": endpoint.Host, "acp_port": endpoint.ACPPort, "code_server_port": endpoint.CodeServerPort,
	})
	if result.Error != nil || result.RowsAffected != 0 {
		return result.Error
	}
	// MySQL may report zero changed rows for a warm, unchanged endpoint.
	if row.Status == models.SandboxStatusRunning && phase == row.RecoveryPhase {
		return s.bridgeObservation(row, resumed).Select("id").Take(&models.Sandbox{}).Error
	}
	return gorm.ErrRecordNotFound
}

func (s *Records) RecordSoloRecoveryFailure(row *sandboxrecord.Resident, message string) {
	updates := map[string]any{"error": message}
	switch row.Status {
	case models.SandboxStatusSaving, models.SandboxStatusResuming, models.SandboxStatusStopped, models.SandboxStatusDeleting:
		// Preserve durable recovery intent and released quota.
	default:
		updates["status"] = models.SandboxStatusError
	}
	if row.RecoveryPhase == models.SandboxRecoveryPhaseAdopted {
		updates["recovery_phase"] = models.SandboxRecoveryPhaseUnset
	}
	s.soloObservation(row).Updates(updates)
}

func (s *Records) RecordBridgePending(row *sandboxrecord.Resident, message string, resumed bool) {
	s.bridgeObservation(row, resumed).Update("error", message)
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
