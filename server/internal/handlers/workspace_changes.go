package handlers

import (
	"context"

	"github.com/cocofhu/grasp/internal/models"
	changes "github.com/cocofhu/grasp/internal/workspacechanges/api/capture"

	changesapi "github.com/cocofhu/grasp/internal/workspacechanges/api"

	changeshttp "github.com/cocofhu/grasp/internal/workspacechanges/httpapi"
	"github.com/gin-gonic/gin"
)

func (h *Handlers) SoloWorkspaceChanges(c *gin.Context) {
	user, ok := h.soloReady(c)
	if !ok {
		return
	}
	session, err := h.Solo.SessionRecord(c.Param("id"), user)
	if err != nil {
		writeError(c, err)
		return
	}
	if session.WorkspaceDeleted {
		writeError(c, changesapi.ErrUnavailable)
		return
	}
	h.serveWorkspaceChanges(c, changes.SpaceScope(session.SpaceID, session.ID, session.Repos), true)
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
			return scope.OwnerID, current.Status == models.SandboxStatusRunning && !current.CleanupPending
		}
	}
	changeshttp.Serve(c, scope, live, opts)
}
