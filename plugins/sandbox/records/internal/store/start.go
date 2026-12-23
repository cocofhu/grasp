package store

import (
	"context"
	"time"

	"gorm.io/gorm"

	sandboxapi "github.com/cocofhu/grasp/plugins/sandbox/records/api"
	"github.com/cocofhu/grasp/plugins/sandbox/records/api/sandboxstate"
	sandboxschema "github.com/cocofhu/grasp/plugins/sandbox/records/schema"
)

// A project keeps its resident ID across allocation attempts. The candidate's
// reservation name prevents a delayed reconciliation from settling a new one.
func (s *Records) initialStart(id uint, reservation string) *gorm.DB {
	return s.db.For(context.Background()).Model(&sandboxschema.Sandbox{}).
		Where("id = ? AND name = ? AND cleanup_pending = ?", id, reservation, false).
		Where("status IN ? OR (status = ? AND start_state = ?)", []sandboxstate.SandboxStatus{sandboxstate.SandboxStatusCreating, sandboxstate.SandboxStatusPulling}, sandboxstate.SandboxStatusError, sandboxstate.SandboxStartChecking)
}

// RenewStartLease can only extend the current reservation. A replacement
// may keep the project row ID but always uses a different reservation name.
func (s *Records) RenewStartLease(ctx context.Context, id uint, reservation string) error {
	db := s.db.For(ctx).WithContext(ctx)
	now, err := leaseTime(db)
	if err != nil {
		return err
	}
	return db.Model(&sandboxschema.Sandbox{}).
		Where("id = ? AND name = ? AND start_state = ?", id, reservation, sandboxstate.SandboxStartAllocating).
		UpdateColumn("updated_at", now).Error
}

// Expiration and renewal compete on the same row. Once checking starts,
// a delayed heartbeat cannot reclaim ownership from the reconciler.
func (s *Records) ExpireStartLeases(ctx context.Context, ttl time.Duration) error {
	db := s.db.For(ctx).WithContext(ctx)
	now, err := leaseTime(db)
	if err != nil {
		return err
	}
	return db.Model(&sandboxschema.Sandbox{}).
		Where("start_state = ? AND updated_at < ? AND cleanup_pending = ?", sandboxstate.SandboxStartAllocating, now.Add(-ttl), false).
		Where("status IN ?", []sandboxstate.SandboxStatus{sandboxstate.SandboxStatusCreating, sandboxstate.SandboxStatusPulling}).
		Update("start_state", sandboxstate.SandboxStartChecking).Error
}

// StartClaimed covers both the original reservation and an adopted gateway ID.
func (s *Records) StartClaimed(ctx context.Context, reservation, name string) (bool, error) {
	var n int64
	err := s.db.For(ctx).WithContext(ctx).Model(&sandboxschema.Sandbox{}).
		Where("name IN ? AND start_state <> ?", []string{reservation, name}, sandboxstate.SandboxStartReleased).
		Count(&n).Error
	return n > 0, err
}

// Claim the failed launch before contacting the gateway. Expiration and
// adoption both revoke the original creator's authority to destroy it.
func (s *Records) RejectStart(id uint, reservation, name, reason string) (bool, error) {
	result := s.initialStart(id, reservation).Where("start_state = ?", sandboxstate.SandboxStartAllocating).
		Updates(map[string]any{"name": name, "status": sandboxstate.SandboxStatusError, "start_state": sandboxstate.SandboxStartDiscarding, "error": reason})
	return result.RowsAffected == 1, result.Error
}

func (s *Records) FinishRejectedStart(id uint, name string) (bool, error) {
	result := s.connection().Model(&sandboxschema.Sandbox{}).
		Where("id = ? AND name = ? AND start_state = ? AND cleanup_pending = ?", id, name, sandboxstate.SandboxStartDiscarding, false).
		Update("start_state", sandboxstate.SandboxStartReleased)
	return result.RowsAffected == 1, result.Error
}

// AdoptPausedStart keeps a confirmed, stopped guest under its gateway ID.
// It must reserve capacity again before resuming the original workspace.
func (s *Records) AdoptPausedStart(id uint, reservation, name string) bool {
	result := s.initialStart(id, reservation).Where("start_state = ?", sandboxstate.SandboxStartChecking).
		Updates(map[string]any{"name": name, "start_state": sandboxstate.SandboxStartNormal,
			"status": sandboxstate.SandboxStatusStopped, "error": ""})
	return result.Error == nil && result.RowsAffected == 1
}

// CheckStart separates uncertain results from new launches still in progress.
func (s *Records) CheckStart(id uint, reservation, message string) error {
	return s.initialStart(id, reservation).Updates(map[string]any{
		"start_state": sandboxstate.SandboxStartChecking, "error": message,
	}).Error
}

func (s *Records) FailStart(id uint, reservation, message string, released bool) (bool, error) {
	state := sandboxstate.SandboxStartChecking
	if released {
		state = sandboxstate.SandboxStartReleased
	}
	result := s.initialStart(id, reservation).Updates(map[string]any{
		"status": sandboxstate.SandboxStatusError, "start_state": state, "error": message,
	})
	return result.RowsAffected != 0, result.Error
}

func (s *Records) CompleteStart(id uint, reservation, name string, services sandboxapi.ResidentServices, gitFingerprint string, at time.Time) (bool, error) {
	result := s.initialStart(id, reservation).Updates(map[string]any{
		"git_bindings_fingerprint": gitFingerprint, "start_state": sandboxstate.SandboxStartNormal,
		"status": sandboxstate.SandboxStatusRunning, "name": name, "supports_acp": services.ACP, "supports_ide": services.IDE, "error": "",
		"last_active_at": at, "model_active_at": at, "updated_at": at,
	})
	return result.RowsAffected != 0, result.Error
}
