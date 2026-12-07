package app

import (
	"context"

	"github.com/cocofhu/grasp/internal/workspacechanges/api"
)

type capture struct {
	service   *Service
	workspace treeReader
}

func Bind(service *Service, workspace treeReader) api.Capture {
	return capture{service: service, workspace: workspace}
}

func (c capture) Initialize(ctx context.Context, scope api.Scope) {
	c.service.Initialize(ctx, c.workspace, scope)
}

func (c capture) Begin(ctx context.Context, scope api.Scope) api.Trees {
	return c.service.Begin(ctx, c.workspace, scope)
}

func (c capture) Finish(ctx context.Context, scope api.Scope, turnID string, before api.Trees, interrupted bool) {
	c.service.Finish(ctx, c.workspace, scope, turnID, before, interrupted)
}

func (c capture) Refresh(ctx context.Context, scope api.Scope) error {
	return c.service.Refresh(ctx, c.workspace, scope)
}
