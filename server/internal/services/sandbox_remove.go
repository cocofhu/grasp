package services

import (
	"context"
	"net/http"
	"os"

	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/prompts"
)

// Destroy removes the workload and every recovery point. Failed cleanup keeps
// a durable row so the sweeper can retry instead of silently leaking storage.
func (s *SandboxService) Destroy(ctx context.Context, id uint) error {
	unlock, err := s.lockSoloRecovery(ctx, id)
	if err != nil {
		return err
	}
	defer unlock()
	row, err := s.Get(id)
	if err != nil {
		return err
	}
	if s.isBusyRow(row) {
		return prompts.APIError(http.StatusConflict, prompts.ErrorsSandboxDestroyBusy, nil)
	}
	s.archiveWorkspaceChanges(ctx, row, nil)
	if err := s.db.Model(&models.Sandbox{}).Where("id = ?", id).Updates(map[string]any{"cleanup_pending": true, "status": models.SandboxStatusDeleting}).Error; err != nil {
		return err
	}
	s.teardownLive(id)
	s.archiveLog(ctx, row.Name)
	if err := s.mgr.DestroyByName(ctx, row.Name); err != nil {
		status, probeErr := s.mgr.ProbeStatus(ctx, row.Name)
		released := probeErr == nil && workloadReleasedStatus(status)
		return s.cleanupFailure(id, err, released)
	}
	// The gateway has completed provider API deletion, not necessarily physical
	// host garbage collection. Local/archive cleanup may still fail; keep its
	// retry row without occupying a released compute slot.
	if err := s.db.Model(&models.Sandbox{}).Where("id = ?", id).Update("status", models.SandboxStatusStopped).Error; err != nil {
		return err
	}
	if err := s.pruneRecoveryPoints(ctx, row, 0); err != nil {
		return s.cleanupFailure(id, err, true)
	}
	if row.HomeDir != "" {
		if err := os.RemoveAll(row.HomeDir); err != nil {
			return s.cleanupFailure(id, err, true)
		}
	}
	if row.Purpose == models.SandboxPurposeSolo {
		defer s.invokeSoloDestroyHook(row.ID)
	}
	if err := s.db.Delete(&models.Sandbox{}, id).Error; err != nil {
		return err
	}
	s.forgetModelActivity(id)
	s.releaseSandboxScope(row.Purpose, row.RunID, "sandbox_destroyed")
	return nil
}
