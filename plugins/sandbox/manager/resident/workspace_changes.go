package resident

import (
	"context"
	"errors"
	"path"

	"gorm.io/gorm"

	"github.com/cocofhu/grasp/plugins/projects/repositories/api/reporef"
	changesapi "github.com/cocofhu/grasp/plugins/projects/workspaces/api/changes"
	captureapi "github.com/cocofhu/grasp/plugins/projects/workspaces/api/changes/capture"
	"github.com/cocofhu/grasp/plugins/sandbox/gateway"
	sandboxrecord "github.com/cocofhu/grasp/plugins/sandbox/records/api/record"
	"github.com/cocofhu/grasp/plugins/sandbox/records/api/sandboxstate"
	sandboxrecords "github.com/cocofhu/grasp/plugins/sandbox/records/api/storage"
)

func (s *Service) SetWorkspaceChanges(changes captureapi.Resident) {
	s.changes = changes
}

func inDirectory(sb *gateway.Sandbox, dir string) captureapi.Guest {
	copy := *sb
	copy.WorkspaceDir = path.Join(copy.WorkspaceDir, dir)
	return &copy
}

// The observer borrows the running resident only for the duration of release.
func (s *Service) beforeWorkspaceRelease(ctx context.Context, row *sandboxrecord.Resident, sb *gateway.Sandbox) {
	if s.changes.Archive == nil || row.Status != sandboxstate.SandboxStatusRunning {
		return
	}
	// BeginSave may already have marked this running guest as saving.
	// Recheck ownership, using the pre-transition status above.
	current, err := s.Get(row.ID)
	if err != nil || !current.HasProject() || current.ProjectID != row.ProjectID || current.ProjectOwner != row.ProjectOwner {
		return
	}
	open := func(dir string) (captureapi.Guest, error) {
		if sb == nil {
			attached, err := s.conversationHandle(ctx, current.ID)
			if err != nil {
				return nil, err
			}
			sb = attached
		}
		return inDirectory(sb, dir), nil
	}
	s.changes.Archive(ctx, func(visit func(captureapi.Checkout) error) error {
		return s.sessions.VisitWorkspaces(ctx, current.ID, current.ProjectID, current.ProjectOwner, func(spaceID, dir string, repos []reporef.SessionRepo) error {
			return visit(captureapi.Checkout{SpaceID: spaceID, Repos: repos, Open: func() (captureapi.Guest, error) { return open(dir) }})
		})
	})
}

// WorkspaceForChanges resolves only the session's own running checkout.
// Listing snapshots never attaches to or wakes a guest.
func (s *Service) WorkspaceForChanges(ctx context.Context, scope changesapi.Scope, workspace string) (changesapi.OpenCheckout, error) {
	if s.changes.Bind == nil || (workspace != "" && workspace != scope.SpaceID) {
		return nil, changesapi.ErrUnavailable
	}
	bound, err := s.sessions.ChatBinding(ctx, scope.SessionID)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, changesapi.ErrUnavailable
		}
		return nil, err
	}
	if bound.SpaceID == "" || bound.SpaceID != scope.SpaceID || bound.ProjectID == "" || bound.UserID == "" || bound.SandboxID == 0 {
		return nil, changesapi.ErrUnavailable
	}
	row, err := sandboxrecords.NewRecords(s.db).Get(bound.SandboxID)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, changesapi.ErrUnavailable
	}
	if err != nil {
		return nil, err
	}
	if row.ProjectID == "" || row.ProjectID != bound.ProjectID || row.ProjectOwner != bound.UserID {
		return nil, changesapi.ErrUnavailable
	}
	if row.Status != sandboxstate.SandboxStatusRunning || row.CleanupPending {
		return nil, changesapi.ErrUnavailable
	}
	return func() (changesapi.Capture, error) {
		sb, err := s.conversationHandle(ctx, row.ID)
		if err != nil {
			return nil, changesapi.ErrUnavailable
		}
		return s.changes.Bind(inDirectory(sb, bound.WorkDir)), nil
	}, nil
}
