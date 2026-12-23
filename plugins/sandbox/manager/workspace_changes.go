package sandboxops

import (
	"context"
	"errors"
	"path"

	"gorm.io/gorm"

	conversationapi "github.com/cocofhu/grasp/plugins/conversation/records/api"
	"github.com/cocofhu/grasp/plugins/projects/repositories/api/reporef"
	changesapi "github.com/cocofhu/grasp/plugins/projects/workspaces/api/changes"
	"github.com/cocofhu/grasp/plugins/projects/workspaces/api/changes/capture"
	"github.com/cocofhu/grasp/plugins/sandbox/gateway"
	sandboxrecord "github.com/cocofhu/grasp/plugins/sandbox/records/api/record"
	"github.com/cocofhu/grasp/plugins/sandbox/records/api/sandboxstate"
	sandboxrecords "github.com/cocofhu/grasp/plugins/sandbox/records/api/storage"
)

// WorkspaceChanges connects directory comparisons to their project resident.
type WorkspaceChanges struct {
	Records  sandboxrecords.Records
	Sessions conversationapi.ProjectSessions
	Bind     func() capture.BindCapture
	Attach   func(context.Context, uint) (*gateway.Sandbox, error)
}

func (p WorkspaceChanges) capture(sb *gateway.Sandbox, dir string) changesapi.Capture {
	copy := *sb
	copy.WorkspaceDir = path.Join(copy.WorkspaceDir, dir)
	return p.Bind()(&copy)
}

func (p WorkspaceChanges) Archive(ctx context.Context, id uint, sb *gateway.Sandbox) {
	if p.Bind() == nil {
		return
	}
	guest, err := p.Records.Get(id)
	if err != nil || !guest.HasProject() {
		return
	}
	_ = p.Sessions.VisitWorkspaces(ctx, id, guest.ProjectID, guest.ProjectOwner, func(spaceID, dir string, repos []reporef.SessionRepo) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		if sb == nil {
			sb, err = p.Attach(ctx, id)
			if err != nil {
				return err
			}
		}
		p.capture(sb, dir).Finish(ctx, capture.SpaceScope(spaceID, "", repos))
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
	if row.ProjectID == "" || row.ProjectID != bound.ProjectID || row.ProjectOwner != bound.UserID {
		return nil, changesapi.ErrUnavailable
	}
	return &sandboxrecord.WorkspaceResident{ID: row.ID, Name: row.Name, Status: row.Status, CleanupPending: row.CleanupPending, WorkDir: bound.WorkDir}, nil
}

func (p WorkspaceChanges) Refresh(ctx context.Context, scope changesapi.Scope, workspace string) error {
	if p.Bind == nil || p.Bind() == nil {
		return changesapi.ErrUnavailable
	}
	row, err := p.Resolve(ctx, scope, workspace)
	if err != nil {
		return err
	}
	if row.Status != sandboxstate.SandboxStatusRunning || row.CleanupPending {
		return changesapi.ErrUnavailable
	}
	sb, err := p.Attach(ctx, row.ID)
	if err != nil {
		return changesapi.ErrUnavailable
	}
	return p.capture(sb, row.WorkDir).Refresh(ctx, scope)
}
