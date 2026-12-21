package store

import (
	"context"
	"errors"
	"slices"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/cocofhu/grasp/internal/models"
	sandboxapi "github.com/cocofhu/grasp/internal/sandbox/api"
	sandboxrecord "github.com/cocofhu/grasp/internal/sandbox/record"
)

// SaveRecoveryPoints compares the last committed list under a row lock. The
// lock covers only the metadata write, never an archive upload or deletion.
func (s *Records) SaveRecoveryPoints(ctx context.Context, id uint, previous, next []models.SandboxRecoveryPoint) (bool, error) {
	var matched bool
	err := s.db.For(ctx).Transaction(func(tx *gorm.DB) error {
		var row models.Sandbox
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Select("id", "recovery_points").First(&row, id).Error; err != nil {
			return err
		}
		matched = slices.EqualFunc(row.RecoveryPoints, previous, sameRecoveryPoint)
		if !matched || slices.EqualFunc(previous, next, sameRecoveryPoint) {
			return nil
		}
		return tx.Model(&row).Select("recovery_points").Updates(&models.Sandbox{RecoveryPoints: next}).Error
	})
	return matched, err
}

func sameRecoveryPoint(a, b models.SandboxRecoveryPoint) bool {
	// JSON drops the monotonic clock and the location name.
	a.CreatedAt, b.CreatedAt = a.CreatedAt.UTC(), b.CreatedAt.UTC()
	return a == b
}

// Recheck the original guest after activity probes and archive uploads.
// A peer can complete a stop and resume using the same ID during either.
func (s *Records) transitionAttempt(row *sandboxrecord.Resident, status models.SandboxStatus) *gorm.DB {
	q := s.connection().Model(&models.Sandbox{}).
		Where("id = ? AND name = ? AND status = ? AND cleanup_pending = ?", row.ID, row.Name, status, false)
	if row.Purpose == models.SandboxPurposeSolo {
		q = q.Where(map[string]any{"model_active_at": row.ModelActiveAt}).
			Where("COALESCE(recovery_phase, ?) = ?", models.SandboxRecoveryPhaseUnset, row.RecoveryPhase)
	}
	return q
}

func (s *Records) BeginSave(row *sandboxrecord.Resident, kind models.SandboxRecoveryKind) error {
	result := s.transitionAttempt(row, models.SandboxStatusRunning).Updates(map[string]any{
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

func (s *Records) MarkReleasing(row *sandboxrecord.Resident) error {
	result := s.transitionAttempt(row, models.SandboxStatusSaving).Update("recovery_phase", models.SandboxRecoveryPhaseReleasing)
	if result.Error == nil && result.RowsAffected == 0 {
		return errors.New("sandbox changed before it could be released")
	}
	return result.Error
}

func commitTransition(result *gorm.DB) error {
	if result.Error == nil && result.RowsAffected == 0 {
		return errors.New("sandbox changed during recovery")
	}
	return result.Error
}

func (s *Records) StopAfterSave(row *sandboxrecord.Resident, at time.Time) error {
	return commitTransition(s.transitionAttempt(row, models.SandboxStatusSaving).Updates(map[string]any{
		"status": models.SandboxStatusStopped, "recovery_kind": row.RecoveryKind, "recovery_phase": "", "error": "", "updated_at": at,
	}))
}

func (s *Records) StopAfterRelease(row *sandboxrecord.Resident) error {
	return commitTransition(s.transitionAttempt(row, row.Status).Where("recovery_phase = ?", models.SandboxRecoveryPhaseReleasing).
		Updates(map[string]any{"status": models.SandboxStatusStopped, "recovery_phase": "", "error": ""}))
}

func (s *Records) RecordReclaimFailure(id uint, phase models.SandboxRecoveryPhase, status, message string) error {
	return s.connection().Model(&models.Sandbox{}).Where("id = ? AND recovery_phase = ? AND cleanup_pending = ?", id, phase, false).
		Updates(map[string]any{"status": status, "error": message}).Error
}

func (s *Records) ResumeGuestAfterInterruptedSave(id uint) error {
	return s.connection().Model(&models.Sandbox{}).Where("id = ? AND status = ?", id, models.SandboxStatusSaving).
		Updates(map[string]any{"status": models.SandboxStatusRunning, "error": ""}).Error
}

// Reserve changes only a stopped resident to resuming. Keep the original
// activity and phase in the write predicate as a second line of defense
// if a worker stalls between the last ownership check and the SQL update.
func (s *Records) resumeAttempt(row *sandboxrecord.Resident) *gorm.DB {
	status := row.Status
	if status == models.SandboxStatusStopped {
		status = models.SandboxStatusResuming
	}
	return s.transitionAttempt(row, status)
}

func (s *Records) RecordResumeFailure(row *sandboxrecord.Resident, status, message string) error {
	return commitTransition(s.resumeAttempt(row).Updates(map[string]any{"status": status, "error": message}))
}

func (s *Records) RecordResumed(row *sandboxrecord.Resident, endpoint sandboxapi.ResidentEndpoint, at time.Time) error {
	return commitTransition(s.resumeAttempt(row).Updates(map[string]any{
		"status": models.SandboxStatusRunning, "error": "", "last_active_at": at, "model_active_at": at,
		"host": endpoint.Host, "acp_port": endpoint.ACPPort, "code_server_port": endpoint.CodeServerPort,
		"model_binding_fingerprint": row.ModelBindingFingerprint, "git_bindings_fingerprint": row.GitBindingsFingerprint,
	}))
}

func (s *Records) AgentLanguageScope(id uint) (sandboxapi.AgentLanguageScope, error) {
	var row models.Sandbox
	err := s.connection().Select("id", "purpose", "run_id", "node_id", "thread_id").First(&row, id).Error
	return sandboxapi.AgentLanguageScope{
		Solo: row.Purpose == models.SandboxPurposeSolo, ThreadID: row.ThreadID, RunID: row.RunID, NodeID: row.NodeID,
	}, err
}

func (s *Records) RecoveryCandidates() ([]sandboxrecord.RecoveryCandidate, error) {
	var rows []models.Sandbox
	if err := s.connection().Find(&rows).Error; err != nil {
		return nil, err
	}
	candidates := make([]sandboxrecord.RecoveryCandidate, len(rows))
	for i, row := range rows {
		candidates[i] = sandboxrecord.RecoveryCandidate{
			ID: row.ID, Name: row.Name, RunID: row.RunID, NodeID: row.NodeID, ThreadID: row.ThreadID,
			Purpose: row.Purpose, Status: row.Status, Phase: row.RecoveryPhase,
			CleanupPending: row.CleanupPending, HasRecoveryPoints: len(row.RecoveryPoints) != 0,
		}
	}
	return candidates, nil
}

func (s *Records) MarkCleanupPending(id uint) (bool, error) {
	result := s.connection().Model(&models.Sandbox{}).Where("id = ?", id).Update("cleanup_pending", true)
	if result.Error != nil || result.RowsAffected != 0 {
		return result.RowsAffected != 0, result.Error
	}
	// MySQL can report zero changed rows on a retry. Only a missing
	// resident is already gone. A pending resident still needs removal.
	var row models.Sandbox
	check := s.connection().Select("cleanup_pending").Find(&row, id)
	if check.Error != nil || check.RowsAffected == 0 {
		return false, check.Error
	}
	if !row.CleanupPending {
		return false, errors.New("sandbox cleanup was not recorded")
	}
	return true, nil
}

func (s *Records) ReconcileRecovery(row sandboxrecord.RecoveryCandidate, kind models.SandboxRecoveryKind, status models.SandboxObservationStatus, message string) error {
	result := s.connection().Model(&models.Sandbox{}).
		Where("id = ? AND name = ? AND status = ? AND cleanup_pending = ?", row.ID, row.Name, row.Status, false).
		Where("COALESCE(recovery_phase, ?) = ?", models.SandboxRecoveryPhaseUnset, row.Phase).
		Updates(map[string]any{"status": status, "recovery_kind": kind, "recovery_phase": models.SandboxRecoveryPhaseUnset, "error": message})
	if result.Error == nil && result.RowsAffected == 0 {
		return errors.New("sandbox changed during recovery")
	}
	return result.Error
}

// BeginLaunch competes with cancellation before any gateway request. A
// launching reservation may own a guest under a different name.
func (s *Records) BeginLaunch(ctx context.Context, id uint, name string) (bool, error) {
	result := s.db.For(ctx).Model(&models.Sandbox{}).
		Where("id = ? AND name = ? AND status = ? AND cleanup_pending = ?", id, name, models.SandboxStatusCreating, false).
		Where("recovery_phase IN ?", []models.SandboxRecoveryPhase{models.SandboxRecoveryPhasePreparing, models.SandboxRecoveryPhaseUnset}).
		Update("recovery_phase", models.SandboxRecoveryPhaseLaunching)
	return result.RowsAffected == 1, result.Error
}

// BeginOpeningRemoval prevents direct destruction from racing a launch or
// ID adoption on another control plane after it read the reservation.
func (s *Records) BeginOpeningRemoval(ctx context.Context, row *sandboxrecord.Resident, guestID string) error {
	updates := map[string]any{"cleanup_pending": true, "status": models.SandboxStatusDeleting}
	// Pin a resolved ID before the first delete. Retries must not depend
	// on a second list or target a new guest with the same label.
	if guestID != "" {
		updates["name"], updates["recovery_phase"] = guestID, models.SandboxRecoveryPhaseAdopted
	}
	result := s.db.For(ctx).Model(&models.Sandbox{}).
		Where("id = ? AND name = ? AND status = ?", row.ID, row.Name, row.Status).
		Where("COALESCE(recovery_phase, ?) = ?", models.SandboxRecoveryPhaseUnset, row.RecoveryPhase).
		Updates(updates)
	if result.Error == nil && result.RowsAffected == 0 {
		return errors.New("sandbox reservation changed during removal")
	}
	return result.Error
}

func (s *Records) FailStart(id uint, name, message string, at time.Time) (bool, error) {
	result := s.connection().Model(&models.Sandbox{}).
		Where("id = ? AND name = ?", id, name).
		Where("recovery_phase IN ? OR (COALESCE(recovery_phase, '') = '' AND status IN ?)",
			[]models.SandboxRecoveryPhase{models.SandboxRecoveryPhasePreparing, models.SandboxRecoveryPhaseLaunching},
			[]models.SandboxStatus{models.SandboxStatusCreating, models.SandboxStatusPulling}).
		Updates(map[string]any{
			"status": models.SandboxStatusError, "error": message, "cleanup_pending": true, "updated_at": at,
		})
	return result.RowsAffected == 1, result.Error
}

func (s *Records) CompleteStart(id uint, name, home string, endpoint sandboxapi.ResidentEndpoint, modelFingerprint, gitFingerprint string, at time.Time) (bool, error) {
	// A replacement may already have adopted and stopped this guest.
	// Only the original launch can publish the initial endpoint.
	result := s.connection().Model(&models.Sandbox{}).Where("id = ?", id).
		Where("recovery_phase = ? OR (purpose = ? AND status IN ?)", models.SandboxRecoveryPhaseLaunching,
			models.SandboxPurposeRun, []models.SandboxStatus{models.SandboxStatusCreating, models.SandboxStatusPulling}).
		Updates(map[string]any{
			"recovery_phase":            models.SandboxRecoveryPhaseUnset,
			"model_binding_fingerprint": modelFingerprint, "git_bindings_fingerprint": gitFingerprint,
			"status": models.SandboxStatusRunning, "name": name, "host": endpoint.Host, "acp_port": endpoint.ACPPort,
			"code_server_port": endpoint.CodeServerPort, "error": "", "home_dir": home,
			"last_active_at": at, "model_active_at": at, "updated_at": at,
		})
	return result.RowsAffected != 0, result.Error
}
