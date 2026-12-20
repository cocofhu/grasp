package store

import (
	"errors"
	"time"

	"github.com/cocofhu/grasp/internal/models"
	sandboxapi "github.com/cocofhu/grasp/internal/sandbox/api"
	sandboxrecord "github.com/cocofhu/grasp/internal/sandbox/api/record"
	sandboxschema "github.com/cocofhu/grasp/internal/sandbox/schema"
)

func (s *Records) SaveRecoveryPoints(id uint, points []sandboxrecord.RecoveryPoint) error {
	return s.connection().Model(&sandboxschema.Sandbox{ID: id}).Select("recovery_points").Updates(&sandboxschema.Sandbox{RecoveryPoints: points}).Error
}

func (s *Records) BeginSave(id uint, kind models.SandboxRecoveryKind) error {
	result := s.connection().Model(&sandboxschema.Sandbox{}).Where("id = ? AND status = ? AND cleanup_pending = ?", id, models.SandboxStatusRunning, false).
		Updates(map[string]any{
			"status": models.SandboxStatusSaving, "recovery_kind": kind,
			"recovery_phase": models.SandboxRecoveryPhaseArchiving, "error": "",
		})
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected != 1 {
		return errors.New("sandbox changed before it could be saved")
	}
	return nil
}

func (s *Records) MarkReleasing(id uint) error {
	return s.connection().Model(&sandboxschema.Sandbox{}).Where("id = ? AND status = ?", id, models.SandboxStatusSaving).
		Update("recovery_phase", models.SandboxRecoveryPhaseReleasing).Error
}

func (s *Records) StopAfterSave(id uint, kind models.SandboxRecoveryKind, at time.Time) error {
	return s.connection().Model(&sandboxschema.Sandbox{}).Where("id = ? AND status = ?", id, models.SandboxStatusSaving).Updates(map[string]any{
		"status": models.SandboxStatusStopped, "recovery_kind": kind, "recovery_phase": "", "error": "", "updated_at": at,
	}).Error
}

func (s *Records) StopAfterRelease(id uint) error {
	return s.connection().Model(&sandboxschema.Sandbox{}).Where("id = ? AND recovery_phase = ?", id, models.SandboxRecoveryPhaseReleasing).
		Updates(map[string]any{"status": models.SandboxStatusStopped, "recovery_phase": "", "error": ""}).Error
}

func (s *Records) RecordReclaimFailure(id uint, phase models.SandboxRecoveryPhase, status, message string) error {
	return s.connection().Model(&sandboxschema.Sandbox{}).Where("id = ? AND recovery_phase = ? AND cleanup_pending = ?", id, phase, false).
		Updates(map[string]any{"status": status, "error": message}).Error
}

func (s *Records) ResumeGuestAfterInterruptedSave(id uint) error {
	return s.connection().Model(&sandboxschema.Sandbox{}).Where("id = ? AND status = ?", id, models.SandboxStatusSaving).
		Updates(map[string]any{"status": models.SandboxStatusRunning, "error": ""}).Error
}

func (s *Records) RecordResumeFailure(id uint, status, message string) error {
	return s.connection().Model(&sandboxschema.Sandbox{}).Where("id = ?", id).Updates(map[string]any{"status": status, "error": message}).Error
}

func (s *Records) RecordResumed(id uint, endpoint sandboxapi.ResidentEndpoint, gitFingerprint string, at time.Time) error {
	return s.connection().Model(&sandboxschema.Sandbox{}).Where("id = ?", id).Updates(map[string]any{
		"status": models.SandboxStatusRunning, "error": "", "last_active_at": at, "model_active_at": at,
		"host": endpoint.Host, "acp_port": endpoint.ACPPort, "code_server_port": endpoint.CodeServerPort,
		"git_bindings_fingerprint": gitFingerprint,
	}).Error
}

func (s *Records) RecoveryCandidates() ([]sandboxrecord.RecoveryCandidate, error) {
	var rows []sandboxschema.Sandbox
	if err := s.connection().Where(projectBinding).Find(&rows).Error; err != nil {
		return nil, err
	}
	candidates := make([]sandboxrecord.RecoveryCandidate, len(rows))
	for i, row := range rows {
		candidates[i] = sandboxrecord.RecoveryCandidate{
			ID: row.ID, Name: row.Name,
			Status: row.Status, Phase: row.RecoveryPhase,
			CleanupPending: row.CleanupPending, HasRecoveryPoints: len(row.RecoveryPoints) != 0,
		}
	}
	return candidates, nil
}

func (s *Records) MarkCleanupPending(id uint) (bool, error) {
	result := s.connection().Model(&sandboxschema.Sandbox{}).Where("id = ?", id).Update("cleanup_pending", true)
	if result.Error != nil || result.RowsAffected != 0 {
		return result.RowsAffected != 0, result.Error
	}
	// MySQL can report zero changed rows on a retry. Only a missing
	// resident is already gone. A pending resident still needs removal.
	var row sandboxschema.Sandbox
	check := s.connection().Select("cleanup_pending").Find(&row, id)
	if check.Error != nil || check.RowsAffected == 0 {
		return false, check.Error
	}
	if !row.CleanupPending {
		return false, errors.New("sandbox cleanup was not recorded")
	}
	return true, nil
}

func (s *Records) ReconcileRecovery(id uint, previous models.SandboxStatus, kind models.SandboxRecoveryKind, status, message string) error {
	return s.connection().Model(&sandboxschema.Sandbox{}).Where("id = ? AND status = ?", id, previous).Updates(map[string]any{
		"status": status, "recovery_kind": kind, "recovery_phase": "", "error": message,
	}).Error
}
