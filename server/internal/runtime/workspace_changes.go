package runtime

import (
	"context"

	"github.com/cocofhu/grasp/internal/workspacechanges"
	changesapi "github.com/cocofhu/grasp/internal/workspacechanges/api"
)

func workspaceChangeScope(req NodeReq, workspace string) changesapi.Scope {
	return workspacechanges.RunScope(req.RunID, workspace, req.NodeID, req.WorkspaceChangeIteration, req.Repos)
}

func (c *acpProvider) trackWorkspaceTurn(ctx context.Context, req *NodeReq) func(bool) {
	if c.opts.WorkspaceChanges == nil || req.WorkspaceChangeTurnID == "" || len(req.Repos) == 0 {
		return func(bool) {}
	}
	turn := workspacechanges.TrackTurn(c.opts.WorkspaceChanges, workspaceChangeScope(*req, ""))
	req.workspaceTurn = turn
	id := req.WorkspaceChangeTurnID
	return func(interrupted bool) { turn.Finish(ctx, id, interrupted) }
}
