package resident

import (
	"context"

	sandboxapi "github.com/cocofhu/grasp/internal/sandbox/api"
	sandboxrecords "github.com/cocofhu/grasp/internal/sandbox/api/storage"
)

// Destroy removes the workload and all recovery points through the resident removal use case.
func (s *Service) Destroy(ctx context.Context, id uint) error {
	return s.removeResident(ctx, id)
}

func (s *Service) loadRemoval(id uint) (sandboxapi.Removal, error) {
	row, err := s.Get(id)
	if err != nil {
		return sandboxapi.Removal{}, err
	}
	records := sandboxrecords.NewRecords(s.db)
	return sandboxapi.Removal{
		Name: row.Name,
		Busy: func() bool { return s.modelBusy(row) },
		ArchiveWorkspace: func(ctx context.Context) {
			s.archiveWorkspaceChanges(ctx, row, nil)
		},
		BeginCleanup: func() error { return records.BeginRemoval(id) },
		CloseAndArchive: func(ctx context.Context) {
			s.teardownLive(id)
			s.archiveLog(ctx, row.Name)
		},
		MarkReleased: func() error { return records.MarkReleased(id) },
		Prune:        func(ctx context.Context) error { return s.pruneRecoveryPoints(ctx, row, 0) },
		CleanupFailure: func(err error, released bool) error {
			return s.cleanupFailure(id, err, released)
		},
		NotifySessions: func() { s.invokeConversationDestroyHook(row.ID) },
		Delete:         func() error { return records.Delete(id) },
		Complete: func() {
			s.forgetModelActivity(id)
		},
	}, nil
}
