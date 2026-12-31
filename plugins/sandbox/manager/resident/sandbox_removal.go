package resident

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/google/uuid"

	apperr "github.com/cocofhu/grasp/kernel/errors"
	sandboxops "github.com/cocofhu/grasp/plugins/sandbox/manager"
	sandboxmsg "github.com/cocofhu/grasp/plugins/sandbox/messages"
	sandboxapi "github.com/cocofhu/grasp/plugins/sandbox/records/api"
	sandboxrecord "github.com/cocofhu/grasp/plugins/sandbox/records/api/record"
	sandboxrecords "github.com/cocofhu/grasp/plugins/sandbox/records/api/storage"
)

// Destroy removes the workload and all recovery points through the resident removal use case.
func (s *Service) Destroy(ctx context.Context, id uint) error {
	return s.removeResident(ctx, id, nil)
}

func (s *Service) removeResident(ctx context.Context, id uint, discard *sandboxrecord.Resident) error {
	remover := sandboxops.Remover{
		Gateway: s.Manager, WorkloadReleased: workloadReleasedStatus,
		LockResident: func(ctx context.Context, id uint) (context.Context, string, func(), error) {
			return s.lockRemoval(ctx, id, discard)
		},
		Load: func(id uint, owner string) (sandboxops.Removal, error) {
			return s.loadRemoval(id, owner, discard)
		},
	}
	return remover.Remove(ctx, id)
}

// A peer may be finishing a save or restore. Wait for its exclusive
// lease while new project use is fenced, then revoke any remaining readers.
func (s *Service) holdProjectRemoval(ctx context.Context, target *sandboxrecord.Resident) (context.Context, string, func(), error) {
	records := sandboxrecords.NewRecords(s.db)
	owner := uuid.NewString()
	for delay := 50 * time.Millisecond; ; delay = min(2*delay, time.Second) {
		err := records.AcquireProjectRemoval(ctx, target, owner, workspaceLease)
		if err == nil {
			work, cancel := context.WithCancel(ctx)
			release := keepLease(work, records, target.ID, owner, cancel, nil, workspaceLease)
			return work, owner, func() { cancel(); release() }, nil
		}
		if !errors.Is(err, sandboxapi.ErrWorkspaceBusy) {
			return nil, "", nil, err
		}
		select {
		case <-ctx.Done():
			return nil, "", nil, ctx.Err()
		case <-time.After(delay):
		}
	}
}

func (s *Service) lockRemoval(ctx context.Context, id uint, discard *sandboxrecord.Resident) (context.Context, string, func(), error) {
	unlock, err := s.lockSandboxRecovery(ctx, id)
	if err != nil {
		return nil, "", nil, err
	}
	var owner string
	var release func()
	if discard != nil {
		ctx, owner, release, err = s.holdProjectRemoval(ctx, discard)
	} else {
		ctx, owner, release, err = s.holdWriter(ctx, id)
	}
	if err != nil {
		unlock()
		if errors.Is(err, sandboxapi.ErrWorkspaceBusy) {
			return nil, "", nil, apperr.APIError(http.StatusConflict, sandboxmsg.ErrorsSandboxDestroyBusy, nil)
		}
		return nil, "", nil, err
	}
	return ctx, owner, func() { release(); unlock() }, nil
}

func (s *Service) loadRemoval(id uint, owner string, discard *sandboxrecord.Resident) (sandboxops.Removal, error) {
	row, err := s.Get(id)
	if err != nil {
		return sandboxops.Removal{}, err
	}
	if row.WorkspaceLeases.Writer != owner {
		return sandboxops.Removal{}, sandboxapi.ErrWorkspaceBusy
	}
	if discard != nil && (!row.MatchesProject(discard.ProjectID, discard.ProjectOwner) || row.Name != discard.Name) {
		return sandboxops.Removal{}, sandboxapi.ErrWorkspaceBusy
	}
	records := sandboxrecords.NewRecords(s.db)
	return sandboxops.Removal{
		Name: row.Name,
		Busy: func() bool { return discard == nil && s.modelBusy(row) },
		ArchiveWorkspace: func(ctx context.Context) {
			if discard == nil {
				s.beforeWorkspaceRelease(ctx, row, nil)
			}
		},
		BeginCleanup: func() error { return records.BeginOwnedRemoval(id, owner, row.Name) },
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
