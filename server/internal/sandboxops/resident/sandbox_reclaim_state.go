package resident

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/cocofhu/grasp/internal/apperr"
	"github.com/cocofhu/grasp/internal/models"
	sandboxapi "github.com/cocofhu/grasp/internal/sandbox/api"
	sandboxrecord "github.com/cocofhu/grasp/internal/sandbox/api/record"
	sandboxrecords "github.com/cocofhu/grasp/internal/sandbox/api/storage"
	"github.com/cocofhu/grasp/internal/sandboxops"
)

// Reclaim saves one successful recovery point before releasing any runtime
// resource. All providers share this state transition and retry path.
func (s *Service) Reclaim(ctx context.Context, id uint) error {
	unlock, err := s.lockSandboxRecovery(ctx, id)
	if err != nil {
		return err
	}
	defer unlock()
	return s.reclaimWorkspace(ctx, id, false, false)
}

// Both idle cleanup paths respect keep-alive and external leases. Only
// the periodic sweep also enforces the idle interval and snapshot policy.
func (s *Service) reclaimLocked(ctx context.Context, id uint, automatic bool) error {
	return s.reclaimWorkspace(ctx, id, true, automatic)
}

func (s *Service) reclaimWorkspace(ctx context.Context, id uint, idleOnly, automatic bool) error {
	owner, release, err := s.holdWorkspace(ctx, id, true)
	if err != nil {
		return err
	}
	defer release()
	row, err := s.Get(id)
	if err != nil {
		return err
	}
	if row.CleanupPending {
		return fmt.Errorf("sandbox is not available for idle recovery")
	}
	if row.RecoveryPhase == models.SandboxRecoveryPhaseReleasing {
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
		if idleOnly {
			return sandboxapi.ErrWorkspaceBusy
		}
		return fmt.Errorf("sandbox has an active task or queued request")
	}
	if idleOnly && (row.KeepAlive || s.externalInUse(row)) {
		return sandboxapi.ErrWorkspaceBusy
	}
	if automatic && !s.idleDue(row, time.Now()) {
		return errors.New("sandbox has recent model activity")
	}
	return s.reclaimWithGuest(ctx, s.reclaimTarget(id, row, owner, idleOnly), automatic)
}

func (s *Service) reclaimTarget(id uint, row *sandboxrecord.Resident, owner string, idleOnly bool) sandboxops.ReclaimTarget {
	records := sandboxrecords.NewRecords(s.db)
	release := s.reclaimRelease(id, row)
	release.RecordStopped = func() error {
		if err := records.StopAfterSave(id, owner, row.RecoveryKind, time.Now()); err != nil {
			return err
		}
		row.Status = models.SandboxStatusStopped
		return nil
	}
	return sandboxops.ReclaimTarget{
		Release:   release,
		IdleSince: s.modelIdleSince(row),
		OpenWorkspace: func(ctx context.Context) (sandboxops.ReclaimWorkspace, error) {
			return s.openReclaimWorkspace(ctx, id, row, idleOnly)
		},
		MarkActivity: func() { s.MarkModelActivity(id) },
		HasBackup:    func() bool { return s.backups != nil },
		BeginSave: func(value string) error {
			kind := models.SandboxRecoveryKind(value)
			// The exclusive workspace lease excludes new connections. A live
			// SSH editor on any controller can still write during a file copy.
			if kind == models.SandboxRecoveryKindFiles && s.externalInUse(row) {
				return workspaceWriteConflict()
			}
			if err := records.BeginSave(id, owner, kind); err != nil {
				return err
			}
			row.RecoveryKind, row.RecoveryPhase = kind, models.SandboxRecoveryPhaseArchiving
			return nil
		},
		MarkReleasing: func() error {
			err := records.MarkReleasing(id, owner)
			if err == nil {
				row.RecoveryPhase = models.SandboxRecoveryPhaseReleasing
			}
			return err
		},
		NotifyPaused: func() {
			s.invokeConversationPausedHook(id)
		},
	}
}

func (s *Service) openReclaimWorkspace(ctx context.Context, id uint, row *sandboxrecord.Resident, idleOnly bool) (sandboxops.ReclaimWorkspace, error) {
	sb, err := s.conversationHandle(ctx, id)
	if err != nil {
		return sandboxops.ReclaimWorkspace{}, err
	}
	var stamp string
	return sandboxops.ReclaimWorkspace{
		Activity: sb.RuntimeActivity,
		Preflight: func(ctx context.Context) error {
			if row.ProjectID == nil || s.validateWorkspace == nil {
				return nil
			}
			if err := s.validateWorkspace(ctx, row.ProjectOwner, *row.ProjectID, sb.WorktreePreflight()); err != nil {
				return fmt.Errorf("cannot stop project. Check workspace directories and branches before retrying: %w", err)
			}
			return nil
		},
		Save: func(ctx context.Context) error {
			before, err := sb.WorkspaceStamp(ctx)
			if err != nil {
				return err
			}
			stamp = before
			return s.saveWorkspace(ctx, row, sb)
		},
		Archive: func(ctx context.Context) { s.archiveWorkspaceChanges(ctx, row, sb) },
		Recheck: func(ctx context.Context, idleSince time.Time) error {
			if err := s.recheckBeforeRelease(ctx, row, sb, idleSince, idleOnly); err != nil {
				return err
			}
			if stamp != "" {
				after, err := sb.WorkspaceStamp(ctx)
				if err != nil {
					return err
				}
				if after != stamp {
					return workspaceWriteConflict()
				}
			}
			return nil
		},
	}, nil
}

func workspaceWriteConflict() error {
	return apperr.Wrap(sandboxapi.ErrWorkspaceBusy, http.StatusConflict, apperr.SandboxWorkspaceBusy,
		"workspace is in use or changed during backup", nil)
}

func (s *Service) reclaimRelease(id uint, row *sandboxrecord.Resident) sandboxops.ReclaimRelease {
	return sandboxops.ReclaimRelease{
		Name:          row.Name,
		RecordFailure: func(ctx context.Context, err error) { s.recordReclaimFailure(ctx, row, err) },
		Teardown:      func() { s.teardownLive(id) },
		Prune:         func(ctx context.Context, keep int) error { return s.pruneRecoveryPoints(ctx, row, keep) },
	}
}

func (s *Service) finishSavedRelease(ctx context.Context, row *sandboxrecord.Resident) error {
	release := s.reclaimRelease(row.ID, row)
	release.RecordStopped = func() error {
		return sandboxrecords.NewRecords(s.db).StopAfterRelease(row.ID, row.WorkspaceLeases.Writer)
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
