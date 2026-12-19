package resident

import (
	"context"

	"github.com/cocofhu/grasp/internal/models"
	changes "github.com/cocofhu/grasp/internal/workspacechanges/api/capture"

	sandboxrecord "github.com/cocofhu/grasp/internal/sandbox/api/record"

	sandbox "github.com/cocofhu/grasp/internal/sandboxgw"

	changesapi "github.com/cocofhu/grasp/internal/workspacechanges/api"
)

type workspaceCapture interface {
	Archive(context.Context, uint, *sandbox.Sandbox)
	Resolve(context.Context, changesapi.Scope, string) (*sandboxrecord.WorkspaceResident, error)
	Refresh(context.Context, changesapi.Scope, string) error
}

func (s *Service) SetWorkspaceChanges(changes changes.BindCapture) {
	s.changes = changes
}

func (s *Service) archiveWorkspaceChanges(ctx context.Context, row *sandboxrecord.Resident, sb *sandbox.Sandbox) {
	if row.Status == models.SandboxStatusRunning {
		s.workspaceCapture.Archive(ctx, row.ID, sb)
	}
}

// WorkspaceForChanges resolves only workspaces owned by the requested
// session. Looking up or refreshing a snapshot never wakes a sandbox.
func (s *Service) WorkspaceForChanges(ctx context.Context, scope changesapi.Scope, workspace string) (*sandboxrecord.WorkspaceResident, error) {
	return s.workspaceCapture.Resolve(ctx, scope, workspace)
}

func (s *Service) RefreshWorkspaceChanges(ctx context.Context, scope changesapi.Scope, workspace string) error {
	return s.workspaceCapture.Refresh(ctx, scope, workspace)
}
