package sandboxops

import (
	"context"
	"errors"

	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/run/sandboxrecovery"
	sandboxrecords "github.com/cocofhu/grasp/internal/sandbox"
	sandboxrecord "github.com/cocofhu/grasp/internal/sandbox/record"
	sandbox "github.com/cocofhu/grasp/internal/sandboxgw"
	"github.com/cocofhu/grasp/internal/solo"
	"github.com/cocofhu/grasp/internal/workspacechanges"
	changesapi "github.com/cocofhu/grasp/internal/workspacechanges/api"
	"gorm.io/gorm"
)

// WorkspaceChanges connects the capture service to the original resident and its owner.
type WorkspaceChanges struct {
	Records *sandboxrecords.Records
	Runs    *sandboxrecovery.Reader
	Solo    *solo.Records
	Bind    func() workspacechanges.BindCapture
	Attach  func(context.Context, uint) (*sandbox.Sandbox, error)
}

func (p WorkspaceChanges) InitializeSolo(ctx context.Context, sb *sandbox.Sandbox, sessionID string) {
	if p.Bind() == nil {
		return
	}
	row, err := p.Solo.InitialWorkspaceCapture(ctx, sessionID)
	if err != nil {
		return
	}
	scope := workspacechanges.SoloScope(row.ID, row.Restarts, row.Repos)
	scope.Workspace = sb.Name
	p.Bind().For(sb).Initialize(ctx, scope)
}

func (p WorkspaceChanges) scope(ctx context.Context, row sandboxrecord.WorkspaceCapture) changesapi.Scope {
	switch row.Purpose {
	case models.SandboxPurposeSolo:
		if session, err := p.Solo.ResidentWorkspaceCapture(ctx, row.ThreadID, row.ID); err == nil {
			scope := workspacechanges.SoloScope(session.ID, session.Restarts, session.Repos)
			scope.Workspace = row.Name
			return scope
		}
	case models.SandboxPurposeRun:
		if repos, err := p.Runs.CaptureRepos(ctx, row.RunID); err == nil {
			return workspacechanges.RunScope(row.RunID, row.Name, row.NodeID, 0, repos)
		}
	}
	return changesapi.Scope{}
}

func (p WorkspaceChanges) Archive(ctx context.Context, row sandboxrecord.WorkspaceCapture, sb *sandbox.Sandbox) {
	if p.Bind() == nil || row.Status != models.SandboxStatusRunning {
		return
	}
	scope := p.scope(ctx, row)
	if len(scope.Repos) == 0 {
		return
	}
	if sb == nil {
		var err error
		sb, err = p.Attach(ctx, row.ID)
		if err != nil {
			return
		}
	}
	p.Bind().For(sb).Finish(ctx, scope, "", nil, false)
}

// Resolve looks up the owned workspace without waking its resident.
func (p WorkspaceChanges) Resolve(ctx context.Context, scope changesapi.Scope, workspace string) (*sandboxrecord.WorkspaceResident, error) {
	var currentID uint
	if scope.Kind == changesapi.SoloOwner && workspace == "" {
		var err error
		currentID, err = p.Solo.CurrentWorkspaceID(ctx, scope.OwnerID)
		if err != nil {
			return nil, err
		}
	}
	row, err := p.Records.WorkspaceResident(ctx, scope, workspace, currentID)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, changesapi.ErrUnavailable
	}
	return row, err
}

func (p WorkspaceChanges) Refresh(ctx context.Context, scope changesapi.Scope, workspace string) error {
	row, err := p.Resolve(ctx, scope, workspace)
	if err != nil {
		return err
	}
	if row.Status != models.SandboxStatusRunning || row.CleanupPending {
		return changesapi.ErrUnavailable
	}
	sb, err := p.Attach(ctx, row.ID)
	if err != nil {
		return changesapi.ErrUnavailable
	}
	scope.Workspace, scope.NodeID = sb.Name, row.NodeID
	return p.Bind().For(sb).Refresh(ctx, scope)
}
