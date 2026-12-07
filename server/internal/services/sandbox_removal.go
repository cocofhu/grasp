package services

import (
	"context"

	"github.com/cocofhu/grasp/internal/models"
	sandboxapi "github.com/cocofhu/grasp/internal/sandbox/api"
)

// Destroy removes the workload and all recovery points through the resident removal use case.
func (s *SandboxService) Destroy(ctx context.Context, id uint) error {
	return s.removeResident(ctx, id)
}

func (s *SandboxService) loadRemoval(id uint) (sandboxapi.Removal, error) {
	row, err := s.Get(id)
	if err != nil {
		return sandboxapi.Removal{}, err
	}
	return sandboxapi.Removal{
		Name: row.Name, HomeDir: row.HomeDir, Solo: row.Purpose == models.SandboxPurposeSolo,
		Busy: func() bool { return s.isBusyRow(row) },
		ArchiveWorkspace: func(ctx context.Context) {
			s.archiveWorkspaceChanges(ctx, row, nil)
		},
		BeginCleanup: func() error {
			return s.db.Model(&models.Sandbox{}).Where("id = ?", id).Updates(map[string]any{
				"cleanup_pending": true, "status": models.SandboxStatusDeleting,
			}).Error
		},
		CloseAndArchive: func(ctx context.Context) {
			s.teardownLive(id)
			s.archiveLog(ctx, row.Name)
		},
		MarkReleased: func() error {
			return s.db.Model(&models.Sandbox{}).Where("id = ?", id).Update("status", models.SandboxStatusStopped).Error
		},
		Prune: func(ctx context.Context) error { return s.pruneRecoveryPoints(ctx, row, 0) },
		CleanupFailure: func(err error, released bool) error {
			return s.cleanupFailure(id, err, released)
		},
		NotifySolo: func() { s.invokeSoloDestroyHook(row.ID) },
		Delete:     func() error { return s.db.Delete(&models.Sandbox{}, id).Error },
		Complete: func() {
			s.forgetModelActivity(id)
			s.releaseSandboxScope(row.Purpose, row.RunID, "sandbox_destroyed")
		},
	}, nil
}
