package resident

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/cocofhu/grasp/internal/models"
	sandboxrecords "github.com/cocofhu/grasp/internal/sandbox"
	sandboxapi "github.com/cocofhu/grasp/internal/sandbox/api"
	sandboxrecord "github.com/cocofhu/grasp/internal/sandbox/record"
)

// Reclaim saves one successful recovery point before releasing any runtime
// resource. All purposes/backends share this state transition and retry path.
func (s *Service) Reclaim(ctx context.Context, id uint) error {
	unlock, err := s.lockSoloRecovery(ctx, id)
	if err != nil {
		return err
	}
	defer unlock()
	return s.reclaimLocked(ctx, id, false)
}

func (s *Service) reclaimLocked(ctx context.Context, id uint, automatic bool) error {
	row, err := s.Get(id)
	if err != nil {
		return err
	}
	if row.CleanupPending {
		return fmt.Errorf("sandbox is not available for idle recovery")
	}
	var confirmStop func() bool
	if !automatic && row.Purpose == models.SandboxPurposeSolo {
		confirmStop, err = s.soloResident.records.PrepareManualSandboxStop(ctx, id)
		if err != nil {
			return err
		}
		if confirmStop == nil {
			return nil // A peer already settled this stop.
		}
	}
	if row.RecoveryPhase == models.SandboxRecoveryPhaseReleasing {
		if row.Purpose == models.SandboxPurposeSolo {
			owned, release, err := s.claimSoloTransition(ctx, id)
			if err != nil {
				return err
			}
			defer release()
			ctx = owned
			row, err = s.Get(id)
			if err != nil || row.CleanupPending || row.RecoveryPhase != models.SandboxRecoveryPhaseReleasing {
				return errors.New("sandbox changed before release")
			}
		}
		return s.finishSavedRelease(ctx, row)
	}
	if row.Status == models.SandboxStatusStopped {
		return nil
	}
	if row.Status != models.SandboxStatusRunning {
		return fmt.Errorf("sandbox is not available for idle recovery")
	}
	if s.modelBusy(row) {
		s.MarkModelActivity(id)
		return fmt.Errorf("sandbox has an active task or queued request")
	}
	if automatic && s.keepAlive(row) {
		return errors.New("automatic reclaim is disabled for this sandbox")
	}
	if automatic && s.externalBusy(id) {
		return errors.New("sandbox has an open external connection")
	}
	if automatic && !s.idleDue(row, time.Now()) {
		return errors.New("sandbox has recent model activity")
	}
	target, done := s.reclaimTarget(ctx, id, row, confirmStop)
	defer done()
	return s.reclaimWithGuest(ctx, target, automatic)
}

func (s *Service) reclaimTarget(ctx context.Context, id uint, row *sandboxrecord.Resident, confirmStop func() bool) (sandboxapi.ReclaimTarget, func()) {
	var unclaim func()
	done := func() {
		if unclaim != nil {
			unclaim()
		}
	}
	records := sandboxrecords.NewRecords(s.db)
	release := s.reclaimRelease(id, row)
	release.RecordStopped = func() error {
		if err := records.StopAfterSave(row, time.Now()); err != nil {
			return err
		}
		done()
		row.Status = models.SandboxStatusStopped
		return nil
	}
	return sandboxapi.ReclaimTarget{
		Release:   release,
		IdleSince: s.modelIdleSince(row),
		OpenWorkspace: func(ctx context.Context) (sandboxapi.ReclaimWorkspace, error) {
			sb, err := s.soloHandle(ctx, id)
			if err != nil {
				return sandboxapi.ReclaimWorkspace{}, err
			}
			return sandboxapi.ReclaimWorkspace{
				Activity: sb.RuntimeActivity,
				Save:     func(ctx context.Context) error { return s.saveWorkspace(ctx, row, sb) },
				Archive:  func(ctx context.Context) { s.archiveWorkspaceChanges(ctx, row, sb) },
				Recheck: func(ctx context.Context, idleSince time.Time, automatic bool) error {
					return s.recheckBeforeRelease(ctx, row, sb, idleSince, automatic)
				},
			}, nil
		},
		MarkActivity: func() { s.MarkModelActivity(id) },
		HasBackup:    func() bool { return s.backups != nil },
		BeginSave: func(value string) (context.Context, error) {
			kind := models.SandboxRecoveryKind(value)
			if err := records.BeginSave(row, kind); err != nil {
				return nil, err
			}
			// Only the winner of BeginSave owns the operation. A pending
			// stop can still be taken over before that conditional write.
			if row.Purpose == models.SandboxPurposeSolo {
				owned, release, err := s.claimSoloTransition(ctx, id)
				if err != nil {
					return nil, err
				}
				unclaim = release
				ctx = owned
				fresh, err := s.Get(id)
				if err != nil || fresh.CleanupPending || fresh.Status != models.SandboxStatusSaving ||
					fresh.RecoveryPhase != models.SandboxRecoveryPhaseArchiving {
					return nil, errors.New("sandbox changed during save")
				}
			}
			row.RecoveryKind, row.RecoveryPhase = kind, models.SandboxRecoveryPhaseArchiving
			return ctx, nil
		},
		MarkReleasing: func() error {
			err := records.MarkReleasing(row)
			if err == nil {
				row.RecoveryPhase = models.SandboxRecoveryPhaseReleasing
			}
			return err
		},
		NotifySolo: func(automatic bool) {
			if row.Purpose != models.SandboxPurposeSolo {
				return
			}
			// The conversation stays open after an idle reclaim. A manual stop
			// changes the session state explicitly.
			if !automatic && (confirmStop == nil || !confirmStop()) {
				return
			}
			s.invokeSoloPausedHook(id)
		},
	}, done
}

func (s *Service) reclaimRelease(id uint, row *sandboxrecord.Resident) sandboxapi.ReclaimRelease {
	return sandboxapi.ReclaimRelease{
		Name:          row.Name,
		RecordFailure: func(ctx context.Context, err error) { s.recordReclaimFailure(ctx, row, err) },
		Teardown:      func() { s.teardownLive(id) },
		Prune:         func(ctx context.Context, keep int) error { return s.pruneRecoveryPoints(ctx, row, keep) },
	}
}

func (s *Service) finishSavedRelease(ctx context.Context, row *sandboxrecord.Resident) error {
	release := s.reclaimRelease(row.ID, row)
	release.RecordStopped = func() error {
		return sandboxrecords.NewRecords(s.db).StopAfterRelease(row)
	}
	return s.finishSavedGuestRelease(ctx, release, func(ctx context.Context) error {
		if row.RecoveryKind == models.SandboxRecoveryKindFiles {
			point, ok := row.LatestRecoveryPoint()
			if !ok {
				return errors.New("release recovery point is missing")
			}
			if err := s.verifyRecoveryPoint(ctx, point); err != nil {
				return err
			}
		} else if row.RecoveryKind != models.SandboxRecoveryKindSnapshot {
			return errors.New("release recovery kind is missing")
		}
		return nil
	})
}
