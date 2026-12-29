package resident

import (
	"context"
	"io/fs"

	workspaceapi "github.com/cocofhu/grasp/plugins/projects/workspaces/api/workspace"
	"github.com/cocofhu/grasp/plugins/sandbox/gateway"
	sandboxapi "github.com/cocofhu/grasp/plugins/sandbox/records/api"
	"github.com/cocofhu/grasp/plugins/sandbox/records/api/sandboxstate"
	sandboxrecords "github.com/cocofhu/grasp/plugins/sandbox/records/api/storage"
)

// interactive checks ownership before wake and pins both uses to the handle
// returned under the recovery lock. Only the editor requires IDE support.
func (s *Service) interactive(ctx context.Context, id uint, owner string, requireIDE bool) (*gateway.Sandbox, error) {
	row, err := sandboxrecords.NewRecords(s.db).GetOwned(ctx, id, owner)
	if err != nil || (requireIDE && !row.SupportsIDE) || s.mgr == nil || s.mgr.Gateway() == nil {
		return nil, errSandboxNotReady
	}
	sb, _, err := s.ensureObserved(ctx, row)
	return sb, err
}

// IDEUpstream keeps login and every HTTP upgrade on one authorized launch.
func (s *Service) IDEUpstream(ctx context.Context, id uint, owner string) (gateway.IDEDialer, string, error) {
	sb, err := s.interactive(ctx, id, owner, true)
	if err != nil {
		return nil, "", err
	}
	if sb.IDE == nil {
		return nil, "", errSandboxNotReady
	}
	return sb.IDE, sb.Password, nil
}

// OpenTerminal resolves the same project location as the Agent. The standalone
// sandbox console has no conversation and keeps its normal login shell.
func (s *Service) OpenTerminal(ctx context.Context, id uint, owner, location string) (*gateway.SSHTerminal, error) {
	unlock, err := s.lockSandboxRecovery(ctx, id)
	if err != nil {
		return nil, err
	}
	defer unlock()
	return s.openTerminalLocked(ctx, id, owner, location, "")
}

func (s *Service) openTerminalLocked(ctx context.Context, id uint, owner, location, allocation string) (*gateway.SSHTerminal, error) {
	if location != "" && !fs.ValidPath(location) || s.mgr == nil || s.mgr.Gateway() == nil {
		return nil, errSandboxNotReady
	}
	row, err := sandboxrecords.NewRecords(s.db).GetOwned(ctx, id, owner)
	if err != nil {
		return nil, errSandboxNotReady
	}
	var sb *gateway.Sandbox
	if allocation != "" {
		// A member may attach only to the originally authorized running
		// allocation. Never wake a paused guest or follow a replacement.
		if allocation != row.Name || !canAttachProject(row) || s.blockedProject(ctx, owner, row.ProjectID) {
			return nil, errSandboxNotReady
		}
		sb, err = s.mgr.AttachWithToken(ctx, allocation, row.Token)
	} else {
		sb, _, err = s.ensureRunningLocked(ctx, row)
	}
	if err != nil {
		return nil, err
	}
	if status := s.mgr.Status(ctx, sb.ID); status != string(sandboxstate.SandboxObservationRunning) {
		return nil, errSandboxNotRunning(status)
	}
	var dir string
	if location != "" {
		dir = workspaceapi.GuestDir(sb.WorkspaceDir, location)
	}
	return sb.OpenTerminal(ctx, dir)
}

// ProjectShellTarget returns only the referenced allocation. A project grant
// must never be expanded to the other sandboxes owned by the same account.
func (s *Service) ProjectShellTarget(ctx context.Context, owner, project string) (*sandboxapi.ConnectionRecord, error) {
	if owner == "" || project == "" || s.blockedProject(ctx, owner, project) {
		return nil, errSandboxNotReady
	}
	row, err := sandboxrecords.NewRecords(s.db).ProjectResident(ctx, owner, project)
	if err != nil || row == nil {
		return nil, err
	}
	if !row.MatchesProject(project, owner) || row.CleanupPending {
		return nil, errSandboxNotReady
	}
	return &sandboxapi.ConnectionRecord{
		ID: row.ID, Name: row.Name, ProjectID: row.ProjectID, ProjectOwner: row.ProjectOwner,
		Status: string(row.Status), Running: canAttachProject(row),
	}, nil
}

// AcquireTerminal pins the guest in the same cross-node activity ledger as
// SSH. The release callback also closes the PTY, including on lease loss.
func (s *Service) AcquireTerminal(ctx context.Context, id uint, owner, location, allocation string) (*gateway.SSHTerminal, func(), error) {
	unlock, err := s.lockSandboxRecovery(ctx, id)
	if err != nil {
		return nil, nil, err
	}
	defer unlock()
	term, err := s.openTerminalLocked(ctx, id, owner, location, allocation)
	if err != nil {
		return nil, nil, err
	}
	release, err := s.holdExternalSession(ctx, id, sandboxrecords.NewRecords(s.db), term, workspaceLease)
	if err != nil {
		_ = term.Close()
		return nil, nil, err
	}
	return term, release, nil
}
