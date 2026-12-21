package resident

import (
	"context"

	"github.com/cocofhu/grasp/internal/models"
	sandboxrecords "github.com/cocofhu/grasp/internal/sandbox"
	sandboxapi "github.com/cocofhu/grasp/internal/sandbox/api"
	sandboxrecord "github.com/cocofhu/grasp/internal/sandbox/record"
	"github.com/cocofhu/grasp/internal/sandboxops"
)

// Destroy removes the workload and all recovery points through the resident removal use case.
func (s *Service) Destroy(ctx context.Context, id uint) error {
	return s.removeResident(ctx, id)
}

// Legacy launches had no phase. A failed start or a previous removal may
// have changed the status without ever recording the guest's endpoint.
func legacyReservation(row *sandboxrecord.Resident) bool {
	if row.Purpose != models.SandboxPurposeSolo || row.RecoveryPhase != models.SandboxRecoveryPhaseUnset {
		return false
	}
	switch row.Status {
	case models.SandboxStatusCreating, models.SandboxStatusPulling:
		return true
	case models.SandboxStatusError, models.SandboxStatusDeleting, models.SandboxStatusStopped:
		return row.Host == "" && row.ACPPort == 0 && row.RecoveryKind == models.SandboxRecoveryKindUnset && len(row.RecoveryPoints) == 0
	default:
		return false
	}
}

func (s *Service) removalGuest(ctx context.Context, name string, legacy bool) (string, bool, error) {
	active, err := sandboxops.SoloLaunch(s.db, name).Active(ctx)
	if err != nil || active {
		return "", active, err
	}
	// Only legacy rows may already contain a gateway ID.
	if legacy {
		name, err = s.Manager().LegacyResidentID(ctx, name)
	} else {
		name, err = s.Manager().CorrelatedID(ctx, name)
	}
	return name, false, err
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
	legacy := legacyReservation(row)
	provisional := legacy || row.RecoveryPhase == models.SandboxRecoveryPhaseLaunching
	opening := provisional || row.RecoveryPhase == models.SandboxRecoveryPhasePreparing || row.RecoveryPhase == models.SandboxRecoveryPhaseAdopted
	if row.RecoveryPhase == models.SandboxRecoveryPhasePreparing {
		name = "" // No gateway request has been issued.
	} else if !launching && provisional {
		name, launching, err = s.removalGuest(ctx, row.Name, legacy)
		if err != nil {
			return sandboxapi.Removal{}, err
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
				return records.BeginOpeningRemoval(ctx, row, name)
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
