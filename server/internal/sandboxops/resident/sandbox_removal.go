package resident

import (
	"context"

	"github.com/cocofhu/grasp/internal/models"
	sandboxrecords "github.com/cocofhu/grasp/internal/sandbox"
	sandboxapi "github.com/cocofhu/grasp/internal/sandbox/api"
)

// Destroy removes the workload and all recovery points through the resident removal use case.
func (s *Service) Destroy(ctx context.Context, id uint) error {
	return s.removeResident(ctx, id)
}

func (s *Service) loadRemoval(id uint) (sandboxapi.Removal, error) {
	// The recovery lock excludes new launches. Check before reading the name
	// so a finishing launch cannot leave us holding a stale placeholder.
	_, launching := s.launching.Load(id)
	row, err := s.Get(id)
	if err != nil {
		return sandboxapi.Removal{}, err
	}
	records := sandboxrecords.NewRecords(s.db)
	// A committed workflow deletion has already retired the session's
	// archives. Neither the first release nor a retry may recreate them.
	archive := true
	if row.CleanupPending && row.Purpose == models.SandboxPurposeSolo && row.RunID != "" {
		_, err := s.soloResident.records.SandboxSessionStatus(id)
		archive = err == nil
	}
	return sandboxapi.Removal{
		Name: row.Name, HomeDir: row.HomeDir, Solo: row.Purpose == models.SandboxPurposeSolo,
		Busy: func() bool { return launching || s.isBusyRow(row) },
		ArchiveWorkspace: func(ctx context.Context) {
			if archive {
				s.archiveWorkspaceChanges(ctx, row, nil)
			}
		},
		BeginCleanup: func() error { return records.BeginRemoval(id) },
		CloseAndArchive: func(ctx context.Context) {
			s.teardownLive(id)
			if archive {
				s.archiveLog(ctx, row.Name)
			}
		},
		MarkReleased: func() error { return records.MarkReleased(id) },
		Prune:        func(ctx context.Context) error { return s.pruneRecoveryPoints(ctx, row, 0) },
		CleanupFailure: func(err error, released bool) error {
			return s.cleanupFailure(id, err, released)
		},
		NotifySolo: func() { s.invokeSoloDestroyHook(row.ID) },
		Delete:     func() error { return records.Delete(id) },
		Complete: func() {
			s.forgetModelActivity(id)
			s.releaseSandboxScope(row.Purpose, row.RunID, "sandbox_destroyed")
		},
	}, nil
}
