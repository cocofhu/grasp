package sandboxops

import (
	"context"
	"errors"
	"path"

	"gorm.io/gorm"

	conversationapi "github.com/cocofhu/grasp/internal/conversation/api"
	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/repositories/api/reporef"
	sandboxrecord "github.com/cocofhu/grasp/internal/sandbox/api/record"
	sandboxrecords "github.com/cocofhu/grasp/internal/sandbox/api/storage"
	sandbox "github.com/cocofhu/grasp/internal/sandboxgw"
	changesapi "github.com/cocofhu/grasp/internal/workspacechanges/api"
	changes "github.com/cocofhu/grasp/internal/workspacechanges/api/capture"
)

// WorkspaceChanges connects directory comparisons to their project resident.
type WorkspaceChanges struct {
	Records  sandboxrecords.Records
	Sessions conversationapi.ProjectSessions
	Bind     func() changes.BindCapture
	Attach   func(context.Context, uint) (*sandbox.Sandbox, error)
}

func (p WorkspaceChanges) capture(sb *sandbox.Sandbox, dir string) changesapi.Capture {
	copy := *sb
	copy.WorkspaceDir = path.Join(copy.WorkspaceDir, dir)
	return p.Bind().For(&copy)
}

func (p WorkspaceChanges) Archive(ctx context.Context, id uint, sb *sandbox.Sandbox) {
	if p.Bind() == nil {
		return
	}
	guest, err := p.Records.Get(id)
	if err != nil || guest.ProjectID == nil || guest.ProjectOwner == "" {
		return
	}
	_ = p.Sessions.VisitWorkspaces(ctx, id, *guest.ProjectID, guest.ProjectOwner, func(spaceID, dir string, repos []reporef.SessionRepo) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		if sb == nil {
			sb, err = p.Attach(ctx, id)
			if err != nil {
				return err
			}
		}
		p.capture(sb, dir).Finish(ctx, changes.SpaceScope(spaceID, "", repos))
		return nil
	})
}

// Resolve never wakes the project and cannot be redirected by a query parameter.
func (p WorkspaceChanges) Resolve(ctx context.Context, scope changesapi.Scope, workspace string) (*sandboxrecord.WorkspaceResident, error) {
	if workspace != "" && workspace != scope.SpaceID {
		return nil, changesapi.ErrUnavailable
	}
	bound, err := p.Sessions.ChatBinding(ctx, scope.SessionID)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, changesapi.ErrUnavailable
		}
		return nil, err
	}
	if bound.SpaceID == "" || bound.SpaceID != scope.SpaceID || bound.ProjectID == "" || bound.UserID == "" || bound.SandboxID == 0 {
		return nil, changesapi.ErrUnavailable
	}
	row, err := p.Records.Get(bound.SandboxID)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, changesapi.ErrUnavailable
	}
	if err != nil {
		return nil, err
	}
	if row.ProjectID == nil || *row.ProjectID != bound.ProjectID || row.ProjectOwner != bound.UserID {
		return nil, changesapi.ErrUnavailable
	}
	return &sandboxrecord.WorkspaceResident{ID: row.ID, Name: row.Name, Status: row.Status, CleanupPending: row.CleanupPending, WorkDir: bound.WorkDir}, nil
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
	return p.capture(sb, row.WorkDir).Refresh(ctx, scope)
}
