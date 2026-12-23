package resident

import (
	"context"

	changesapi "github.com/cocofhu/grasp/plugins/projects/workspaces/api/changes"
	captureapi "github.com/cocofhu/grasp/plugins/projects/workspaces/api/changes/capture"
	"github.com/cocofhu/grasp/plugins/sandbox/gateway"
	sandboxrecord "github.com/cocofhu/grasp/plugins/sandbox/records/api/record"
	"github.com/cocofhu/grasp/plugins/sandbox/records/api/sandboxstate"
)

type workspaceCapture interface {
	Archive(context.Context, uint, *gateway.Sandbox)
	Resolve(context.Context, changesapi.Scope, string) (*sandboxrecord.WorkspaceResident, error)
	Refresh(context.Context, changesapi.Scope, string) error
}

func (s *Service) SetWorkspaceChanges(changes captureapi.BindCapture) {
	s.changes = changes
}

func (s *Service) archiveWorkspaceChanges(ctx context.Context, row *sandboxrecord.Resident, sb *gateway.Sandbox) {
	if row.Status == sandboxstate.SandboxStatusRunning {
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
