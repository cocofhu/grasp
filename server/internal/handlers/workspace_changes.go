package handlers

import (
	"context"
	"strconv"

	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/workspacechanges"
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
	h.serveWorkspaceChanges(c, workspacechanges.SoloScope(session.ID, session.Restarts, session.Repos), true)
}

func (h *Handlers) RunWorkspaceChanges(c *gin.Context) {
	run, ok := h.Runs.Get(c.Param("id"))
	if !ok {
		writeError(c, errRunNotFound)
		return
	}
	iteration, _ := strconv.Atoi(c.Query("iteration"))
	live := run.Status != models.RunStatusCompleted && run.Status != models.RunStatusFailed && run.Status != models.RunStatusCancelled
	h.serveWorkspaceChanges(c, workspacechanges.RunScope(run.ID, "", c.Query("nodeId"), iteration, run.Repos), live)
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
			return current.Name, current.Status == models.SandboxStatusRunning && !current.CleanupPending
		}
	}
	changeshttp.Serve(c, scope, live, opts)
}
