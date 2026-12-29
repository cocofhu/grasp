package resident

import (
	"context"
	"errors"
	"fmt"
	"io"

	"github.com/cocofhu/grasp/kernel/i18n"
	"github.com/cocofhu/grasp/plugins/sandbox/gateway"
	sandboxops "github.com/cocofhu/grasp/plugins/sandbox/manager"
	sandboxmsg "github.com/cocofhu/grasp/plugins/sandbox/messages"
	sandboxapi "github.com/cocofhu/grasp/plugins/sandbox/records/api"
	sandboxrecord "github.com/cocofhu/grasp/plugins/sandbox/records/api/record"
	"github.com/cocofhu/grasp/plugins/sandbox/records/api/sandboxstate"
	sandboxrecords "github.com/cocofhu/grasp/plugins/sandbox/records/api/storage"
)

// EnsureRunning restores the newest successful point before publishing a
// running environment. It never falls back to an older point on corruption.
//
// Deprecated: use EnsureRunningByName for preview requests or Wake for an explicit wake.
func (s *Service) EnsureRunning(ctx context.Context, id uint) (*gateway.Sandbox, bool, error) {
	observed, err := s.Get(id)
	if err != nil {
		return nil, false, err
	}
	return s.ensureObserved(ctx, observed)
}

func (s *Service) ensureObserved(ctx context.Context, observed *sandboxrecord.Resident) (*gateway.Sandbox, bool, error) {
	unlock, err := s.lockSandboxRecovery(ctx, observed.ID)
	if err != nil {
		return nil, false, err
	}
	defer unlock()
	return s.ensureRunningLocked(ctx, observed)
}

func (s *Service) ensureRunningLocked(ctx context.Context, observed *sandboxrecord.Resident) (*gateway.Sandbox, bool, error) {
	id := observed.ID
	row, err := s.Get(id)
	if err != nil {
		return nil, false, err
	}
	// A concurrent successful wake can be shared. A newer stop must
	// outlive requests queued behind the old local recovery lock.
	if row.ProjectOwner != observed.ProjectOwner || row.ProjectID != observed.ProjectID || row.Name != observed.Name || (row.Status != sandboxstate.SandboxStatusRunning && !observed.UpdatedAt.Equal(row.UpdatedAt)) {
		return nil, false, sandboxapi.ErrWorkspaceBusy
	}
	if s.blockedProject(ctx, row.ProjectOwner, row.ProjectID) {
		return nil, false, errSandboxNotReady
	}
	if !row.HasProject() {
		return nil, false, errors.New("sandbox has no project owner")
	}
	if row.StartState != sandboxstate.SandboxStartNormal {
		return nil, false, errors.New("project allocation not ready")
	}
	if row.CleanupPending || row.Status == sandboxstate.SandboxStatusDeleting {
		return nil, false, errors.New("sandbox cancellation cleanup is in progress")
	}
	if row.WorkspaceLeases.Writer != "" {
		return nil, false, errors.New("sandbox save is in progress")
	}
	// The running fast path only attaches. Take the shared database writer
	// before any operation which can change the guest or its reservation.
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	var release func()
	defer func() {
		if release != nil {
			release()
		}
	}()
	claim := func() error {
		if release != nil {
			return nil
		}
		owner, unlock, err := s.watchWorkspace(ctx, id, true, cancel)
		if err != nil {
			return err
		}
		release = unlock
		current, err := s.Get(id)
		if err != nil {
			return err
		}
		if current.WorkspaceLeases.Writer != owner || current.CleanupPending ||
			current.Status != row.Status || current.RecoveryPhase != row.RecoveryPhase ||
			!current.UpdatedAt.Equal(row.UpdatedAt) {
			return sandboxapi.ErrWorkspaceBusy
		}
		row.WorkspaceLeases = current.WorkspaceLeases
		row.PendingChatReleases = current.PendingChatReleases
		return nil
	}
	if row.RecoveryPhase == sandboxstate.SandboxRecoveryPhaseReleasing {
		if err := claim(); err != nil {
			return nil, false, err
		}
		// A late edit cancels the release and lets us attach to the original guest.
		if err := s.finishSavedRelease(ctx, row); err != nil &&
			!(errors.Is(err, sandboxapi.ErrWorkspaceBusy) && row.RecoveryPhase == sandboxstate.SandboxRecoveryPhaseUnset) {
			return nil, false, fmt.Errorf("complete saved sandbox release: %w", err)
		}
	}
	return s.resumeGuest(ctx, s.resumeTarget(id, row, claim), func() (gateway.Spec, error) {
		return s.prepareRecoveryInputs(row)
	})
}

func (s *Service) resumeTarget(id uint, row *sandboxrecord.Resident, claim func() error) sandboxops.ResumeTarget {
	records := sandboxrecords.NewRecords(s.db)
	check := func(ctx context.Context) error { return s.checkWriter(ctx, row) }
	return sandboxops.ResumeTarget{
		Check: check,
		Missing: func(err error) {
			if row.Status != sandboxstate.SandboxStatusResuming || claim() != nil {
				return
			}
			if records.RecordResumeFailure(id, row.WorkspaceLeases.Writer, string(sandboxstate.SandboxStatusStopped), truncErr(err)) == nil {
				s.invokeConversationPausedHook(id)
			}
		},
		Validate: func(ctx context.Context, sb *gateway.Sandbox) error {
			return s.validateResumedWorkspace(ctx, row, sb, check)
		},
		Name: row.Name, Password: row.Token,
		RecordedRunning: row.Status == sandboxstate.SandboxStatusRunning,
		InterruptedSave: row.Status == sandboxstate.SandboxStatusSaving,
		SavedFiles:      row.RecoveryKind == sandboxstate.SandboxRecoveryKindFiles,
		SavedSnapshot:   row.RecoveryKind == sandboxstate.SandboxRecoveryKindSnapshot,
		DetectRecovery:  row.RecoveryKind == sandboxstate.SandboxRecoveryKindUnset,
		RecoverOriginal: func() error {
			if err := claim(); err != nil {
				return err
			}
			if err := records.ResumeGuestAfterInterruptedSave(id, row.WorkspaceLeases.Writer); err != nil {
				return err
			}
			row.Status, row.RecoveryPhase = sandboxstate.SandboxStatusRunning, sandboxstate.SandboxRecoveryPhaseUnset
			return nil
		},
		Touch:        func() { s.TouchActivity(id) },
		NotifyPaused: func() { s.invokeConversationPausedHook(row.ID) },
		LatestPoint: func() (sandboxops.ResumePoint, bool) {
			point, ok := row.LatestRecoveryPoint()
			if !ok {
				return sandboxops.ResumePoint{}, false
			}
			return sandboxops.ResumePoint{
				Key: point.Key, Verify: func(ctx context.Context) error { return s.verifyRecoveryPoint(ctx, point) },
				Restore: func(ctx context.Context, extract func(context.Context, io.Reader) error) error {
					guarded := func(ctx context.Context, data io.Reader) error {
						if err := check(ctx); err != nil {
							return err
						}
						return extract(ctx, data)
					}
					if err := s.restoreWorkspace(ctx, guarded, point); err != nil {
						return err
					}
					if err := check(ctx); err != nil {
						return err
					}
					return s.sessions.PrepareRestoredSessions(ctx, id)
				},
			}, true
		},
		Reserve: func() (func(bool), error) {
			if err := claim(); err != nil {
				return nil, err
			}
			return s.reserveSandbox(id, row.WorkspaceLeases.Writer)
		},
		Teardown: func() { s.teardownLive(id) },
		RecordFailure: func(err error, stopped bool) {
			failedStatus := "error"
			if stopped {
				failedStatus = "stopped"
			}
			message := sandboxmsg.StoredFailureText(i18n.EN, i18n.NewError(sandboxmsg.StatusRestoreIncompleteKept, i18n.Args{"Detail": err}))
			_ = records.RecordResumeFailure(id, row.WorkspaceLeases.Writer, failedStatus, message)
		},
		RecordRunning: func(services sandboxapi.ResidentServices) error {
			return recordReadyGuest(records, row, services)
		},
	}
}

func (s *Service) validateResumedWorkspace(ctx context.Context, row *sandboxrecord.Resident, sb *gateway.Sandbox, check func(context.Context) error) error {
	if row.ProjectID != "" && s.validateWorkspace != nil {
		if err := s.validateWorkspace(ctx, row.ProjectOwner, row.ProjectID, sb); err != nil {
			return err
		}
	} else if sb.RestoringWorkspace() {
		return errors.New("missing project workspace validator")
	}
	if err := sb.ConfirmWorkspace(ctx, check); err != nil {
		return err
	}
	return s.releaseClosedChats(ctx, row, sb)
}

func recordReadyGuest(records sandboxrecords.Records, row *sandboxrecord.Resident, services sandboxapi.ResidentServices) error {
	now, err := records.ActivityTime(context.Background())
	if err != nil {
		return err
	}
	return records.RecordResumed(row.ID, row.WorkspaceLeases.Writer, services, row.GitBindingsFingerprint, now)
}
