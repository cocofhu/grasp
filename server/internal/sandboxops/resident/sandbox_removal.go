package resident

import (
	"context"

	"github.com/cocofhu/grasp/internal/models"
	sandboxrecords "github.com/cocofhu/grasp/internal/sandbox"
	sandboxapi "github.com/cocofhu/grasp/internal/sandbox/api"
	"github.com/cocofhu/grasp/internal/sandboxops"
)

// Destroy removes the workload and all recovery points through the resident removal use case.
func (s *Service) Destroy(ctx context.Context, id uint) error {
	return s.removeResident(ctx, id)
}

func (s *Service) loadRemoval(ctx context.Context, id uint) (sandboxapi.Removal, error) {
	// The recovery lock excludes new launches on this instance. A peer
	// may still be preparing the guest or persisting its gateway ID.
	_, launching := s.launching.Load(id)
	row, err := s.Get(id)
	if err != nil {
		return sandboxapi.Removal{}, err
	}
	records := sandboxrecords.NewRecords(s.db)
	name := row.Name
	opening := row.RecoveryPhase == models.SandboxRecoveryPhasePreparing || row.RecoveryPhase == models.SandboxRecoveryPhaseLaunching
	if row.RecoveryPhase == models.SandboxRecoveryPhasePreparing {
		name = "" // No gateway request has been issued.
	} else if !launching && row.RecoveryPhase == models.SandboxRecoveryPhaseLaunching {
		launching, err = sandboxops.SoloLaunch(s.db, row.Name).Active(ctx)
		if err != nil {
			return sandboxapi.Removal{}, err
		}
		if !launching {
			// A missing provider ID can mean that the save and the
			// compensating delete both failed. Keep the original correlation
			// in storage until deletion is confirmed.
			name, err = s.Manager().CorrelatedID(ctx, row.Name)
			if err != nil {
				return sandboxapi.Removal{}, err
			}
		}
	}
	// A committed workflow deletion has already retired the session's
	// archives. Neither the first release nor a retry may recreate them.
	archive := !opening
	if archive && row.CleanupPending && row.Purpose == models.SandboxPurposeSolo && row.RunID != "" {
		_, err := s.soloResident.records.SandboxSessionStatus(id)
		archive = err == nil
	}
	return sandboxapi.Removal{
		Name: name, HomeDir: row.HomeDir, Solo: row.Purpose == models.SandboxPurposeSolo,
		Busy: func() bool { return launching || s.isBusyRow(row) },
		ArchiveWorkspace: func(ctx context.Context) {
			if archive {
				s.archiveWorkspaceChanges(ctx, row, nil)
			}
		},
		BeginCleanup: func() error {
			if opening {
				return records.BeginOpeningRemoval(ctx, row)
			}
			return records.BeginRemoval(id)
		},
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
