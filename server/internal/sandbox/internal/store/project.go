package store

import (
	"context"
	"errors"
	"time"

	"github.com/cocofhu/grasp/internal/models"
	sandboxrecord "github.com/cocofhu/grasp/internal/sandbox/api/record"
)

// ProjectResident reads the durable allocation, including stopped guests.
// The unique project key arbitrates admission across service processes.
func (s *Records) ProjectResident(ctx context.Context, user, projectID string) (*sandboxrecord.Resident, error) {
	var row models.Sandbox
	res := s.db.For(ctx).Where("project_id = ? AND project_owner = ?", projectID, user).Limit(1).Find(&row)
	if res.Error != nil || res.RowsAffected == 0 {
		return nil, res.Error
	}
	return (*sandboxrecord.Resident)(&row), nil
}

// RetryProjectStart only replaces a failed initial reservation. A previously
// running guest must go through recovery, never through a fresh clone.
func (s *Records) RetryProjectStart(ctx context.Context, reservation string, row *sandboxrecord.Resident) error {
	r := s.db.For(ctx).Model(&models.Sandbox{}).Where("id = ? AND name = ? AND status = ? AND acp_port = 0 AND cleanup_pending = ? AND start_state = ?", row.ID, reservation, models.SandboxStatusError, false, models.SandboxStartReleased).
		Updates(map[string]any{"status": models.SandboxStatusCreating, "start_state": models.SandboxStartNormal, "name": row.Name, "token": row.Token, "error": "", "created_at": time.Now()})
	if r.Error == nil && r.RowsAffected != 1 {
		return errors.New("guest allocation changed")
	}
	return r.Error
}

func (s *Records) RecordPaused(id uint, name string) bool {
	r := s.connection().Model(&models.Sandbox{}).Where("id = ? AND name = ? AND status = ? AND cleanup_pending = ?", id, name, models.SandboxStatusRunning, false).Update("status", models.SandboxStatusStopped)
	return r.Error == nil && r.RowsAffected == 1
}
