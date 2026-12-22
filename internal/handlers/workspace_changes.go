package handlers

import (
	"context"

	"github.com/gin-gonic/gin"

	changesapi "github.com/cocofhu/grasp/internal/worktree/api"
	"github.com/cocofhu/grasp/internal/worktree/api/capture"

	"github.com/cocofhu/grasp/internal/models"
)

func (h *Handlers) ResolveWorkspaceChanges(c *gin.Context) (*changesapi.Access, func(*gin.Context, error)) {
	user, ok := h.conversationReady(c)
	if !ok {
		return nil, nil
	}
	session, err := h.Conversation.SessionRecord(c.Param("id"), user)
	if err != nil {
		writeError(c, err)
		return nil, nil
	}
	opts := &changesapi.Access{Scope: capture.SpaceScope(session.SpaceID, session.ID, session.Repos), Live: !session.WorkspaceDeleted, Reader: h.Changes}
	if sbx := h.Sbx; sbx != nil {
		opts.Refresh = sbx.RefreshWorkspaceChanges
		opts.CurrentWorkspace = func(ctx context.Context, scope changesapi.Scope, workspace string) (string, bool) {
			current, _ := sbx.WorkspaceForChanges(ctx, scope, workspace)
			if current == nil {
				return "", false
			}
			return scope.SpaceID, current.Status == models.SandboxStatusRunning && !current.CleanupPending
		}
	}
	return opts, writeError
}
