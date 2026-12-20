package store

import (
	"context"
	"time"

	"gorm.io/gorm"

	"github.com/cocofhu/grasp/internal/models"
	sandboxapi "github.com/cocofhu/grasp/internal/sandbox/api"
	sandboxschema "github.com/cocofhu/grasp/internal/sandbox/schema"
)

// A project keeps its resident ID across allocation attempts. The candidate's
// reservation name prevents a delayed reconciliation from settling a new one.
func (s *Records) initialStart(id uint, reservation string) *gorm.DB {
	return s.db.For(context.Background()).Model(&sandboxschema.Sandbox{}).
		Where("id = ? AND name = ? AND cleanup_pending = ?", id, reservation, false).
		Where("status IN ? OR (status = ? AND start_state = ?)", []models.SandboxStatus{models.SandboxStatusCreating, models.SandboxStatusPulling}, models.SandboxStatusError, models.SandboxStartChecking)
}

// AdoptPausedStart keeps a confirmed, stopped guest under its gateway ID.
// It must reserve capacity again before resuming the original workspace.
func (s *Records) AdoptPausedStart(id uint, reservation, name string) bool {
	result := s.initialStart(id, reservation).Where("start_state = ?", models.SandboxStartChecking).
		Updates(map[string]any{"name": name, "start_state": models.SandboxStartNormal,
			"status": models.SandboxStatusStopped, "error": ""})
	return result.Error == nil && result.RowsAffected == 1
}

// CheckStart separates uncertain results from new launches still in progress.
func (s *Records) CheckStart(id uint, reservation, message string) error {
	return s.initialStart(id, reservation).Updates(map[string]any{
		"start_state": models.SandboxStartChecking, "error": message,
	}).Error
}

func (s *Records) FailStart(id uint, reservation, message string, released bool) (bool, error) {
	state := models.SandboxStartChecking
	if released {
		state = models.SandboxStartReleased
	}
	result := s.initialStart(id, reservation).Updates(map[string]any{
		"status": models.SandboxStatusError, "start_state": state, "error": message,
	})
	return result.RowsAffected != 0, result.Error
}

func (s *Records) CompleteStart(id uint, reservation, name string, endpoint sandboxapi.ResidentEndpoint, gitFingerprint string, at time.Time) (bool, error) {
	result := s.initialStart(id, reservation).Updates(map[string]any{
		"git_bindings_fingerprint": gitFingerprint, "start_state": models.SandboxStartNormal,
		"status": models.SandboxStatusRunning, "name": name, "host": endpoint.Host, "acp_port": endpoint.ACPPort,
		"code_server_port": endpoint.CodeServerPort, "error": "",
		"last_active_at": at, "model_active_at": at, "updated_at": at,
	})
	return result.RowsAffected != 0, result.Error
}
