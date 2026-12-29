package resident

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"time"

	apperr "github.com/cocofhu/grasp/kernel/errors"
	sandboxcodes "github.com/cocofhu/grasp/plugins/sandbox/api/errcodes"
	"github.com/cocofhu/grasp/plugins/sandbox/gateway"
	sandboxops "github.com/cocofhu/grasp/plugins/sandbox/manager"
	sandboxapi "github.com/cocofhu/grasp/plugins/sandbox/records/api"
	sandboxrecord "github.com/cocofhu/grasp/plugins/sandbox/records/api/record"
	"github.com/cocofhu/grasp/plugins/sandbox/records/api/sandboxstate"
	sandboxrecords "github.com/cocofhu/grasp/plugins/sandbox/records/api/storage"
)

// Reclaim saves one successful recovery point before releasing any runtime
// resource. All providers share this state transition and retry path.
func (s *Service) Reclaim(ctx context.Context, id uint) error {
	observed, err := s.Get(id)
	if err != nil {
		return err
	}
	return s.reclaimObserved(ctx, observed, false)
}

// Project lifecycle changes must respect active connections even on guests
// where an explicit manual stop can suspend an external editor in a snapshot.
func (s *Service) reclaimObserved(ctx context.Context, observed *sandboxrecord.Resident, projectLifecycle bool) error {
	id := observed.ID
	unlock, err := s.lockSandboxRecovery(ctx, id)
	if err != nil {
		return err
	}
	defer unlock()
	return s.reclaimWorkspace(ctx, id, reclaimRequest{observed: observed, projectLifecycle: projectLifecycle})
}

// Both idle cleanup paths respect keep-alive and external leases. Only
// the periodic sweep also enforces the idle interval and snapshot policy.
func (s *Service) reclaimLocked(ctx context.Context, id uint, automatic bool) error {
	return s.reclaimWorkspace(ctx, id, reclaimRequest{automatic: automatic})
}

type reclaimRequest struct {
	observed                    *sandboxrecord.Resident
	automatic, projectLifecycle bool
}

func (s *Service) reclaimWorkspace(ctx context.Context, id uint, request reclaimRequest) error {
	observed, automatic := request.observed, request.automatic
	idleOnly := observed == nil
	ctx, owner, release, err := s.holdWriter(ctx, id)
	if err != nil {
		return err
	}
	defer release()
	row, err := s.Get(id)
	if err != nil {
		return err
	}
	if observed != nil && row.Status != sandboxstate.SandboxStatusStopped && (observed.Name != row.Name || !observed.UpdatedAt.Equal(row.UpdatedAt)) {
		return sandboxapi.ErrWorkspaceBusy
	}
	if row.WorkspaceLeases.Writer != owner {
		return sandboxapi.ErrWorkspaceBusy
	}
	if row.CleanupPending {
		return fmt.Errorf("sandbox is not available for idle recovery")
	}
	if row.RecoveryPhase == sandboxstate.SandboxRecoveryPhaseReleasing {
		return s.finishSavedRelease(ctx, row)
	}
	if row.Status == sandboxstate.SandboxStatusStopped {
		return nil
	}
	if row.Status != sandboxstate.SandboxStatusRunning {
		return fmt.Errorf("sandbox is not available for idle recovery")
	}
	if s.modelBusy(row) {
		s.MarkModelActivity(id)
		return workspaceWriteConflict()
	}
	// Check under the exclusive database lease. Another controller could
	// have opened a terminal since the project impact report was prepared.
	if idleOnly && row.KeepAlive || (idleOnly || request.projectLifecycle) && s.externalInUse(row) {
		return sandboxapi.ErrWorkspaceBusy
	}
	if automatic {
		now, err := sandboxrecords.NewRecords(s.db).ActivityTime(ctx)
		if err != nil {
			return err
		}
		if !s.idleDue(row, now) {
			return errors.New("sandbox has recent model activity")
		}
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
		row.Status = sandboxstate.SandboxStatusStopped
		return nil
	}
	return sandboxops.ReclaimTarget{
		Release:   release,
		IdleSince: s.modelIdleSince(row),
		OpenWorkspace: func(ctx context.Context) (sandboxops.ReclaimWorkspace, error) {
			return s.openReclaimWorkspace(ctx, id, row, idleOnly)
		},
		RecheckPaused: func(ctx context.Context, idleSince time.Time) error {
			status, err := s.mgr.ProbeStatus(ctx, row.Name)
			if err != nil {
				return err
			}
			if status != string(sandboxstate.SandboxObservationStopped) && status != string(sandboxstate.SandboxObservationExited) {
				return errors.New("snapshot guest is no longer confirmed paused")
			}
			return s.recheckReleasePolicy(row, idleSince, idleOnly)
		},
		HasBackup: func() bool { return s.backups != nil },
		BeginSave: func(value string) error {
			kind := sandboxstate.SandboxRecoveryKind(value)
			// The exclusive workspace lease excludes new connections. A live
			// SSH editor on any controller can still write during a file copy.
			if kind == sandboxstate.SandboxRecoveryKindFiles && s.externalInUse(row) {
				return workspaceWriteConflict()
			}
			if err := records.BeginSave(id, owner, kind); err != nil {
				return err
			}
			row.RecoveryKind, row.RecoveryPhase = kind, sandboxstate.SandboxRecoveryPhaseArchiving
			return nil
		},
		MarkReleasing: func() error {
			if row.RecoveryKind == sandboxstate.SandboxRecoveryKindFiles {
				row.RecoveryPoints[0].Deleting = false
			}
			err := records.MarkReleasing(row, owner, idleOnly)
			if errors.Is(err, sandboxapi.ErrWorkspaceBusy) {
				return workspaceWriteConflict()
			}
			if err == nil {
				row.RecoveryPhase = sandboxstate.SandboxRecoveryPhaseReleasing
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
		CheckActivity: func(ctx context.Context, kind sandboxstate.SandboxRecoveryKind) error {
			return s.checkGuestActivity(ctx, id, sb, kind)
		},
		Preflight: func(ctx context.Context) error {
			if row.ProjectID == "" || s.validateWorkspace == nil {
				return nil
			}
			if err := s.validateWorkspace(ctx, row.ProjectOwner, row.ProjectID, sb.WorktreePreflight()); err != nil {
				return fmt.Errorf("cannot stop project. Check workspace directories and branches before retrying: %w", err)
			}
			return nil
		},
		Save: func(ctx context.Context) error {
			before, err := sb.WorkspaceStamp(ctx)
			if err != nil {
				return err
			}
			if err := s.saveWorkspace(ctx, row, sb); err != nil {
				return err
			}
			stamp = before
			row.RecoveryPoints[0].WorkspaceStamp = before
			return nil
		},
		Archive: func(ctx context.Context) { s.beforeWorkspaceRelease(ctx, row, sb) },
		Recheck: func(ctx context.Context, idleSince time.Time) error {
			if err := verifyWorkspaceStamp(ctx, sb, stamp); err != nil {
				return err
			}
			return s.recheckBeforeRelease(ctx, row, sb, idleSince, idleOnly)
		},
	}, nil
}

func verifyWorkspaceStamp(ctx context.Context, sb *gateway.Sandbox, before string) error {
	if before == "" {
		return nil
	}
	after, err := sb.WorkspaceStamp(ctx)
	if err != nil {
		return err
	}
	if after != before {
		return workspaceWriteConflict()
	}
	return nil
}

func workspaceWriteConflict() error {
	return apperr.Wrap(sandboxapi.ErrWorkspaceBusy, http.StatusConflict, sandboxcodes.SandboxWorkspaceBusy,
		"workspace is in use or changed during backup", nil)
}

func (s *Service) checkWriter(ctx context.Context, row *sandboxrecord.Resident) error {
	return sandboxrecords.NewRecords(s.db).CheckWorkspace(ctx, row.ID, row.WorkspaceLeases.Writer)
}

func (s *Service) reclaimRelease(id uint, row *sandboxrecord.Resident) sandboxops.ReclaimRelease {
	retry := row.RecoveryPhase == sandboxstate.SandboxRecoveryPhaseReleasing
	return sandboxops.ReclaimRelease{
		Name: row.Name,
		Stop: func(ctx context.Context, keep int) error {
			if err := s.checkWriter(ctx, row); err != nil {
				return err
			}
			switch row.RecoveryKind {
			case sandboxstate.SandboxRecoveryKindFiles:
				return s.stopFileGuest(ctx, row, keep, retry)
			case sandboxstate.SandboxRecoveryKindSnapshot:
				if retry {
					if err := s.recheckSnapshotRetry(ctx, row); err != nil {
						return err
					}
				}
				return s.mgr.Stop(ctx, row.Name, keep)
			default:
				return errors.New("release recovery kind is missing")
			}
		},
		RecordFailure: func(ctx context.Context, err error) {
			if row.RecoveryPhase != sandboxstate.SandboxRecoveryPhaseUnset {
				s.recordReclaimFailure(ctx, row, err)
			}
		},
		Teardown: func() { s.teardownLive(id) },
		Prune:    func(ctx context.Context, keep int) error { return s.pruneRecoveryPoints(ctx, row, keep) },
	}
}

// A durable pause may have lost its response. Only probe an original guest
// that is still running. A paused guest has no reachable Runner.
func (s *Service) recheckSnapshotRetry(ctx context.Context, row *sandboxrecord.Resident) error {
	status, err := s.mgr.ProbeStatus(ctx, row.Name)
	if err != nil {
		return err
	}
	if workloadReleasedStatus(status) || status == string(sandboxstate.SandboxObservationPending) {
		return nil
	}
	if status != string(sandboxstate.SandboxObservationRunning) {
		return errors.New("cannot confirm snapshot status before release")
	}
	sb, err := s.conversationHandle(ctx, row.ID)
	if err != nil {
		return err
	}
	if err := s.recheckBeforeRelease(ctx, row, sb, s.modelIdleSince(row), false); err != nil {
		return err
	}
	return s.checkWriter(ctx, row)
}

func (s *Service) finishSavedRelease(ctx context.Context, row *sandboxrecord.Resident) error {
	release := s.reclaimRelease(row.ID, row)
	release.RecordStopped = func() error {
		if err := sandboxrecords.NewRecords(s.db).StopAfterRelease(row.ID, row.WorkspaceLeases.Writer); err != nil {
			return err
		}
		row.Status, row.RecoveryPhase = sandboxstate.SandboxStatusStopped, sandboxstate.SandboxRecoveryPhaseUnset
		return nil
	}
	return s.finishSavedGuestRelease(ctx, release)
}

// Only the first point belongs to this release. An older archive cannot
// authorize deletion when the current one is unavailable.
func (s *Service) stopFileGuest(ctx context.Context, row *sandboxrecord.Resident, keep int, retry bool) error {
	if len(row.RecoveryPoints) == 0 || row.RecoveryPoints[0].Deleting || row.RecoveryPoints[0].Key == "" {
		return errors.New("release recovery point is missing")
	}
	point := row.RecoveryPoints[0]
	if retry {
		status, err := s.mgr.ProbeStatus(ctx, row.Name)
		if err != nil {
			return err
		}
		if status != string(sandboxstate.SandboxObservationRunning) && !workloadReleasedStatus(status) && status != string(sandboxstate.SandboxObservationPending) {
			return errors.New("cannot confirm workspace status before release")
		}
	}
	if err := s.checkWriter(ctx, row); err != nil {
		return err
	}
	plan, err := s.mgr.PrepareFileStop(ctx, row.Name)
	// Only a first attempt rejected before preparation is known to
	// have neither sealed the guest nor issued a confirmation.
	if !retry && errors.Is(err, gateway.ErrFileStopUnsupported) {
		status, probeErr := s.mgr.ProbeStatus(ctx, row.Name)
		if probeErr == nil && status == string(sandboxstate.SandboxObservationRunning) {
			return s.withdrawFileRelease(row, err)
		}
	}
	if err != nil {
		return err
	}
	if !retry && !plan.Seal {
		return errors.New("original workspace is no longer running")
	}
	if plan.Seal {
		if err := s.sealFileGuest(ctx, row, point, retry); err != nil {
			return err
		}
	} else if err := s.verifyRecoveryPoint(ctx, point); err != nil {
		return err
	}
	if err := s.checkWriter(ctx, row); err != nil {
		return err
	}
	return s.mgr.ConfirmFileStop(ctx, row.Name, keep, plan)
}

// The mount remains read-only through provider destruction, including a
// lost response. A new preparation supersedes the previous confirmation
// before we can make a retained workspace writable again.
func (s *Service) sealFileGuest(ctx context.Context, row *sandboxrecord.Resident, point sandboxrecord.RecoveryPoint, retry bool) error {
	sb, err := s.conversationHandle(ctx, row.ID)
	if err != nil {
		return err
	}
	busy, err := sb.RuntimeActivity(ctx)
	if err != nil {
		return err
	}
	withdraw := func() error {
		if err := s.checkWriter(ctx, row); err != nil {
			return err
		}
		if err := sb.SetWorkspaceReadOnly(ctx, point.Key, false); err != nil {
			return err
		}
		return s.withdrawFileRelease(row, workspaceWriteConflict())
	}
	if busy || s.modelBusy(row) || s.externalInUse(row) || point.WorkspaceStamp == "" || (retry && s.verifyRecoveryPoint(ctx, point) != nil) {
		return withdraw()
	}
	if err := s.checkWriter(ctx, row); err != nil {
		return err
	}
	if err := sb.SetWorkspaceReadOnly(ctx, point.Key, true); err != nil {
		return errors.Join(withdraw(), err)
	}
	if err := verifyWorkspaceStamp(ctx, sb, point.WorkspaceStamp); err != nil {
		return errors.Join(withdraw(), err)
	}
	// Even a sealed tree cannot tell us about an approval or a new terminal.
	if err := s.recheckBeforeRelease(ctx, row, sb, s.modelIdleSince(row), false); err != nil {
		return errors.Join(withdraw(), err)
	}
	return nil
}

// Reopen the original guest. Only a new save may stop it now.
func (s *Service) withdrawFileRelease(row *sandboxrecord.Resident, cause error) error {
	if len(row.RecoveryPoints) > 0 {
		row.RecoveryPoints[0].Deleting = true
	}
	records := sandboxrecords.NewRecords(s.db)
	if err := records.WithdrawFileRelease(row.ID, row.WorkspaceLeases.Writer, row.RecoveryPoints); err != nil {
		return errors.Join(cause, err)
	}
	row.Status, row.RecoveryPhase = sandboxstate.SandboxStatusRunning, sandboxstate.SandboxRecoveryPhaseUnset
	return cause
}
