package handlers

import (
	"context"

	"github.com/gin-gonic/gin"

	changesapi "github.com/cocofhu/grasp/internal/changes/api"
	"github.com/cocofhu/grasp/internal/changes/api/capture"
	changeshttp "github.com/cocofhu/grasp/internal/changes/httpapi"
	"github.com/cocofhu/grasp/internal/models"
)

func (h *Handlers) ConversationWorkspaceChanges(c *gin.Context) {
	user, ok := h.conversationReady(c)
	if !ok {
		return
	}
	session, err := h.Conversation.SessionRecord(c.Param("id"), user)
	if err != nil {
		writeError(c, err)
		return
	}
	if session.WorkspaceDeleted {
		writeError(c, changesapi.ErrUnavailable)
		return
	}
	h.serveWorkspaceChanges(c, capture.SpaceScope(session.SpaceID, session.ID, session.Repos), true)
}

func (h *Handlers) serveWorkspaceChanges(c *gin.Context, scope changesapi.Scope, live bool) {
	opts := changeshttp.Options{Reader: h.Changes, WriteError: writeError}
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
	changeshttp.Serve(c, scope, live, opts)
}
