package services

import (
	"context"

	"github.com/cocofhu/grasp/internal/models"
	sandboxapi "github.com/cocofhu/grasp/internal/sandbox/api"
	sandbox "github.com/cocofhu/grasp/internal/sandboxgw"
	"github.com/cocofhu/grasp/internal/workspacechanges"
	changesapi "github.com/cocofhu/grasp/internal/workspacechanges/api"
)

type workspaceCapture interface {
	InitializeSolo(context.Context, *sandbox.Sandbox, string)
	Archive(context.Context, sandboxapi.WorkspaceCapture, *sandbox.Sandbox)
	Resolve(context.Context, changesapi.Scope, string) (*sandboxapi.WorkspaceResident, error)
	Refresh(context.Context, changesapi.Scope, string) error
}

func (s *SandboxService) SetWorkspaceChanges(changes workspacechanges.BindCapture) {
	s.changes = changes
}

func (s *SandboxService) initializeSoloWorkspaceChanges(ctx context.Context, sb *sandbox.Sandbox, sessionID string) {
	s.workspaceCapture.InitializeSolo(ctx, sb, sessionID)
}

func (s *SandboxService) archiveWorkspaceChanges(ctx context.Context, row *models.Sandbox, sb *sandbox.Sandbox) {
	s.workspaceCapture.Archive(ctx, sandboxapi.WorkspaceCapture{
		WorkspaceResident: sandboxapi.WorkspaceResident{
			ID: row.ID, Name: row.Name, NodeID: row.NodeID, Status: row.Status, CleanupPending: row.CleanupPending,
		},
		Purpose: row.Purpose, ThreadID: row.ThreadID, RunID: row.RunID,
	}, sb)
}

// WorkspaceForChanges resolves only workspaces owned by the requested run or
// Solo session. Looking up or refreshing a snapshot never wakes a sandbox.
func (s *SandboxService) WorkspaceForChanges(ctx context.Context, scope changesapi.Scope, workspace string) (*sandboxapi.WorkspaceResident, error) {
	return s.workspaceCapture.Resolve(ctx, scope, workspace)
}

func (s *SandboxService) RefreshWorkspaceChanges(ctx context.Context, scope changesapi.Scope, workspace string) error {
	return s.workspaceCapture.Refresh(ctx, scope, workspace)
}
