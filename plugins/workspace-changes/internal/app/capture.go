package app

import (
	"context"

	"github.com/cocofhu/grasp/internal/worktree"
	"github.com/cocofhu/grasp/internal/worktree/api"
)

type capture struct {
	service   *Service
	workspace worktree.Snapshots
}

func Bind(service *Service, workspace worktree.Snapshots) api.Capture {
	return capture{service: service, workspace: workspace}
}

func (c capture) Initialize(ctx context.Context, scope api.Scope) {
	c.service.Initialize(ctx, c.workspace, scope)
}

func (c capture) Finish(ctx context.Context, scope api.Scope) {
	c.service.Finish(ctx, c.workspace, scope)
}

func (c capture) Refresh(ctx context.Context, scope api.Scope) error {
	return c.service.Refresh(ctx, c.workspace, scope)
}
