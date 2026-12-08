package services

import (
	"context"
	sandboxapi "github.com/cocofhu/grasp/internal/sandbox/api"

	"github.com/cocofhu/grasp/internal/models"
)

// ResumeSolo restores the common sandbox recovery point, then reconnects the
// Solo resident. Process memory survives only with a snapshot provider.
func (s *SandboxService) ResumeSolo(ctx context.Context, id uint) (bool, error) {
	sb, warm, err := s.EnsureRunning(ctx, id)
	if err != nil {
		return false, err
	}
	row, err := s.Get(id)
	if err != nil {
		return false, err
	}
	if !warm {
		s.db.Model(&models.SoloSession{}).Where("sandbox_id = ?", id).Update("resume_context_pending", true)
	}
	return warm, s.recordSoloRecovered(row, sb)
}

// soloSessionStopped keeps background recovery from starting a sandbox the
// user stopped.
func (s *SandboxService) soloSessionStopped(row *sandboxapi.Resident) bool {
	var session models.SoloSession
	return row.ThreadID != "" && s.db.First(&session, "id = ?", row.ThreadID).Error == nil &&
		(session.Status == models.SoloStatusStopped || session.Status == models.SoloStatusStopping)
}
