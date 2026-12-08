package resident

import (
	"context"

	sandboxrecord "github.com/cocofhu/grasp/internal/sandbox/record"
	sandbox "github.com/cocofhu/grasp/internal/sandboxgw"
	"github.com/cocofhu/grasp/internal/workspacechanges"
	changesapi "github.com/cocofhu/grasp/internal/workspacechanges/api"
)

type workspaceCapture interface {
	InitializeSolo(context.Context, *sandbox.Sandbox, string)
	Archive(context.Context, sandboxrecord.WorkspaceCapture, *sandbox.Sandbox)
	Resolve(context.Context, changesapi.Scope, string) (*sandboxrecord.WorkspaceResident, error)
	Refresh(context.Context, changesapi.Scope, string) error
}

func (s *Service) SetWorkspaceChanges(changes workspacechanges.BindCapture) {
	s.changes = changes
}

func (s *Service) initializeSoloWorkspaceChanges(ctx context.Context, sb *sandbox.Sandbox, sessionID string) {
	s.workspaceCapture.InitializeSolo(ctx, sb, sessionID)
}

func (s *Service) archiveWorkspaceChanges(ctx context.Context, row *sandboxrecord.Resident, sb *sandbox.Sandbox) {
	s.workspaceCapture.Archive(ctx, sandboxrecord.WorkspaceCapture{
		WorkspaceResident: sandboxrecord.WorkspaceResident{
			ID: row.ID, Name: row.Name, NodeID: row.NodeID, Status: row.Status, CleanupPending: row.CleanupPending,
		},
		Purpose: row.Purpose, ThreadID: row.ThreadID, RunID: row.RunID,
	}, sb)
}

// WorkspaceForChanges resolves only workspaces owned by the requested run or
// Solo session. Looking up or refreshing a snapshot never wakes a sandbox.
func (s *Service) WorkspaceForChanges(ctx context.Context, scope changesapi.Scope, workspace string) (*sandboxrecord.WorkspaceResident, error) {
	return s.workspaceCapture.Resolve(ctx, scope, workspace)
}

func (s *Service) RefreshWorkspaceChanges(ctx context.Context, scope changesapi.Scope, workspace string) error {
	return s.workspaceCapture.Refresh(ctx, scope, workspace)
}
