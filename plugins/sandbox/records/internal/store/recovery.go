package store

import (
	"errors"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	sandboxapi "github.com/cocofhu/grasp/plugins/sandbox/records/api"
	sandboxrecord "github.com/cocofhu/grasp/plugins/sandbox/records/api/record"
	"github.com/cocofhu/grasp/plugins/sandbox/records/api/sandboxstate"
	sandboxschema "github.com/cocofhu/grasp/plugins/sandbox/records/schema"
)

// Check the writer and mutate the row in one short transaction. A delayed
// archive result must not overwrite a newer writer's recovery points, even
// when both operations reached the same phase.
func (s *Records) withSaveOwner(id uint, owner string, update func(*gorm.DB) error) error {
	return s.connection().Transaction(func(tx *gorm.DB) error {
		var row sandboxschema.Sandbox
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Select("workspace_leases").First(&row, id).Error; err != nil {
			return err
		}
		if err := liveWorkspace(tx, &row); err != nil {
			return err
		}
		if owner == "" || row.WorkspaceLeases.Writer != owner {
			return errLeaseLost
		}
		return update(tx.Model(&sandboxschema.Sandbox{ID: id}))
	})
}

func (s *Records) SaveRecoveryPoints(id uint, owner string, points []sandboxrecord.RecoveryPoint) error {
	update := func(q *gorm.DB) error {
		return q.Select("recovery_points").Updates(&sandboxschema.Sandbox{RecoveryPoints: points}).Error
	}
	if owner == "" {
		// Standalone retention cleanup does not start a new save.
		return update(s.connection().Model(&sandboxschema.Sandbox{ID: id}))
	}
	return s.withSaveOwner(id, owner, update)
}

func savedTransition(result *gorm.DB) error {
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected != 1 {
		return errors.New("sandbox changed during save")
	}
	return nil
}

func (s *Records) BeginSave(id uint, owner string, kind sandboxstate.SandboxRecoveryKind) error {
	return s.withSaveOwner(id, owner, func(q *gorm.DB) error {
		return savedTransition(q.Where("status = ? AND cleanup_pending = ?", sandboxstate.SandboxStatusRunning, false).
			Updates(map[string]any{
				"status": sandboxstate.SandboxStatusSaving, "recovery_kind": kind,
				"recovery_phase": sandboxstate.SandboxRecoveryPhaseArchiving, "error": "",
			}))
	})
}

func (s *Records) MarkReleasing(row *sandboxrecord.Resident, owner string, idleOnly bool) error {
	return s.withSaveOwner(row.ID, owner, func(q *gorm.DB) error {
		// A peer can report new work between the last guest probe and this
		// write. Only automatic reclamation also depends on keep-alive.
		q = q.Where(map[string]any{"model_active_at": row.ModelActiveAt})
		if idleOnly {
			q = q.Where("keep_alive = ?", false)
		}
		// Publish the verified archive and authorize release in one write.
		// Before this transition a crash must leave only a cleanup candidate.
		result := q.Where("status = ? AND recovery_phase = ? AND cleanup_pending = ?", sandboxstate.SandboxStatusSaving, sandboxstate.SandboxRecoveryPhaseArchiving, false).
			Select("recovery_phase", "recovery_points").Updates(&sandboxschema.Sandbox{
			RecoveryPhase: sandboxstate.SandboxRecoveryPhaseReleasing, RecoveryPoints: row.RecoveryPoints,
		})
		if result.Error == nil && result.RowsAffected == 0 {
			return sandboxapi.ErrWorkspaceBusy
		}
		return savedTransition(result)
	})
}

// WithdrawFileRelease restores access to the confirmed original guest and
// retires the rejected archive in the same transaction. It must never displace
// a previous verified backup during retention cleanup.
func (s *Records) WithdrawFileRelease(id uint, owner string, points []sandboxrecord.RecoveryPoint) error {
	return s.withSaveOwner(id, owner, func(q *gorm.DB) error {
		return savedTransition(q.Where("recovery_phase = ? AND recovery_kind = ? AND cleanup_pending = ?", sandboxstate.SandboxRecoveryPhaseReleasing, sandboxstate.SandboxRecoveryKindFiles, false).
			Select("status", "recovery_phase", "recovery_points", "error").Updates(&sandboxschema.Sandbox{
			Status: sandboxstate.SandboxStatusRunning, RecoveryPoints: points,
		}))
	})
}

func (s *Records) StopAfterSave(id uint, owner string, kind sandboxstate.SandboxRecoveryKind, at time.Time) error {
	return s.withSaveOwner(id, owner, func(q *gorm.DB) error {
		return savedTransition(q.Where("status = ? AND recovery_phase = ?", sandboxstate.SandboxStatusSaving, sandboxstate.SandboxRecoveryPhaseReleasing).
			Updates(map[string]any{
				"status": sandboxstate.SandboxStatusStopped, "recovery_kind": kind, "recovery_phase": "", "error": "", "updated_at": at,
			}))
	})
}

func (s *Records) StopAfterRelease(id uint, owner string) error {
	return s.withSaveOwner(id, owner, func(q *gorm.DB) error {
		return q.Where("recovery_phase = ?", sandboxstate.SandboxRecoveryPhaseReleasing).
			Updates(map[string]any{"status": sandboxstate.SandboxStatusStopped, "recovery_phase": "", "error": ""}).Error
	})
}

func (s *Records) RecordReclaimFailure(id uint, owner string, phase sandboxstate.SandboxRecoveryPhase, status, message string) error {
	return s.withSaveOwner(id, owner, func(q *gorm.DB) error {
		q = q.Where("recovery_phase = ? AND cleanup_pending = ?", phase, false)
		if status == string(sandboxstate.SandboxStatusRunning) {
			return reopenAfterArchive(q, message)
		}
		return q.Updates(map[string]any{"status": status, "error": message}).Error
	})
}

// A release intent belongs to the stop protocol. Neither startup observation
// nor a late resume result can supersede it.
func beforeRelease(q *gorm.DB) *gorm.DB {
	return q.Where("recovery_phase <> ? AND cleanup_pending = ?", sandboxstate.SandboxRecoveryPhaseReleasing, false)
}

// A failed or abandoned archive leaves the original guest authoritative.
// Clear the phase atomically with reopening it for project readers.
func reopenAfterArchive(q *gorm.DB, message string) error {
	return savedTransition(beforeRelease(q).Where("status = ?", sandboxstate.SandboxStatusSaving).
		Updates(map[string]any{"status": sandboxstate.SandboxStatusRunning, "recovery_phase": sandboxstate.SandboxRecoveryPhaseUnset, "error": message}))
}

func (s *Records) ResumeGuestAfterInterruptedSave(id uint, owner string) error {
	return s.withSaveOwner(id, owner, func(q *gorm.DB) error {
		return reopenAfterArchive(q, "")
	})
}

func (s *Records) RecordResumeFailure(id uint, owner string, status, message string) error {
	return s.withSaveOwner(id, owner, func(q *gorm.DB) error {
		return savedTransition(beforeRelease(q).Updates(map[string]any{"status": status, "error": message}))
	})
}

func (s *Records) RecordResumed(id uint, owner string, services sandboxapi.ResidentServices, gitFingerprint string, at time.Time) error {
	return s.withSaveOwner(id, owner, func(q *gorm.DB) error {
		// A provider can pause during an archive. A successful start finishes
		// that interrupted archive, but cannot supersede a committed release.
		return savedTransition(beforeRelease(q).
			Updates(map[string]any{
				"status": sandboxstate.SandboxStatusRunning, "recovery_phase": sandboxstate.SandboxRecoveryPhaseUnset, "error": "",
				"last_active_at": at, "model_active_at": at,
				"supports_acp": services.ACP, "supports_ide": services.IDE,
				"git_bindings_fingerprint": gitFingerprint,
			}))
	})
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
			CleanupPending: row.CleanupPending, RecoveryPoints: row.RecoveryPoints,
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

func (s *Records) ReconcileRecovery(id uint, owner string, previous sandboxstate.SandboxStatus, kind sandboxstate.SandboxRecoveryKind, status, message string) error {
	return s.withSaveOwner(id, owner, func(q *gorm.DB) error {
		return savedTransition(beforeRelease(q).Where("status = ?", previous).Updates(map[string]any{
			"status": status, "recovery_kind": kind, "recovery_phase": sandboxstate.SandboxRecoveryPhaseUnset, "error": message,
		}))
	})
}
