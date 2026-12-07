package runtime

import (
	"context"

	sandbox "github.com/cocofhu/grasp/internal/sandboxgw"
	"github.com/cocofhu/grasp/internal/workspacechanges"
	changesapi "github.com/cocofhu/grasp/internal/workspacechanges/api"
)

func workspaceChangeScope(req NodeReq, workspace string) changesapi.Scope {
	return workspacechanges.RunScope(req.RunID, workspace, req.NodeID, req.WorkspaceChangeIteration, req.Repos)
}

type workspaceTurn struct {
	captureFor workspacechanges.BindCapture
	scope      changesapi.Scope
	sb         *sandbox.Sandbox
	before     changesapi.Trees
}

func (c *acpProvider) trackWorkspaceTurn(ctx context.Context, req *NodeReq) func(bool) {
	if c.opts.WorkspaceChanges == nil || req.WorkspaceChangeTurnID == "" || len(req.Repos) == 0 {
		return func(bool) {}
	}
	turn := &workspaceTurn{captureFor: c.opts.WorkspaceChanges, scope: workspaceChangeScope(*req, "")}
	req.workspaceTurn = turn
	id := req.WorkspaceChangeTurnID
	return func(interrupted bool) {
		turn.captureFor.For(turn.sb).Finish(ctx, turn.scope, id, turn.before, interrupted)
	}
}

// Capture before a restored session replays history or contacts the model.
// A replacement workspace starts its own comparison.
func (t *workspaceTurn) capture(ctx context.Context, sb *sandbox.Sandbox) {
	if t == nil || sb == nil {
		return
	}
	t.sb = sb
	if t.scope.Workspace == sb.Name {
		return
	}
	t.scope.Workspace = sb.Name
	t.before = t.captureFor.For(sb).Begin(ctx, t.scope)
}
