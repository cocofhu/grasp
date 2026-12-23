package app

import (
	"context"

	changesapi "github.com/cocofhu/grasp/plugins/projects/workspaces/api/changes"
	"github.com/cocofhu/grasp/plugins/projects/workspaces/api/worktree"
)

type capture struct {
	service   *Service
	workspace worktree.Snapshots
}

func Bind(service *Service, workspace worktree.Snapshots) changesapi.Capture {
	return capture{service: service, workspace: workspace}
}

func (c capture) Initialize(ctx context.Context, scope changesapi.Scope) {
	c.service.Initialize(ctx, c.workspace, scope)
}

func (c capture) Finish(ctx context.Context, scope changesapi.Scope) {
	c.service.Finish(ctx, c.workspace, scope)
}

func (c capture) Refresh(ctx context.Context, scope changesapi.Scope) error {
	return c.service.Refresh(ctx, c.workspace, scope)
}
