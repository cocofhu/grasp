package handlers

import (
	"errors"
	"net/http"
	"strconv"

	"github.com/cocofhu/grasp/internal/apperr"
	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/services"
	"github.com/cocofhu/grasp/internal/workspacechanges"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

func (h *Handlers) SoloWorkspaceChanges(c *gin.Context) {
	user, ok := h.soloReady(c)
	if !ok {
		return
	}
	session, err := h.Solo.Require(c.Param("id"), user)
	if err != nil {
		writeError(c, err)
		return
	}
	h.serveWorkspaceChanges(c, services.SoloWorkspaceChangeScope(session), true)
}

func (h *Handlers) RunWorkspaceChanges(c *gin.Context) {
	run, ok := h.Runs.Get(c.Param("id"))
	if !ok {
		writeError(c, errRunNotFound)
		return
	}
	iteration, _ := strconv.Atoi(c.Query("iteration"))
	live := run.Status != models.RunStatusCompleted && run.Status != models.RunStatusFailed && run.Status != models.RunStatusCancelled
	h.serveWorkspaceChanges(c, workspacechanges.Scope{
		Kind: models.WorkspaceChangesRun, OwnerID: run.ID, Repos: run.Repos,
		NodeID: c.Query("nodeId"), Iteration: iteration,
	}, live)
}

func (h *Handlers) serveWorkspaceChanges(c *gin.Context, scope workspacechanges.Scope, live bool) {
	if h.Changes == nil {
		writeError(c, apperr.New(http.StatusServiceUnavailable, apperr.WorkspaceChangesUnavailable, "workspace changes unavailable", nil))
		return
	}
	c.Header("Cache-Control", "private, no-store")
	ctx := c.Request.Context()
	if id := c.Param("snapshotId"); id != "" {
		file, err := h.Changes.File(ctx, scope.Kind, scope.OwnerID, id, c.Param("fileId"))
		if err != nil {
			writeWorkspaceChangesError(c, err)
			return
		}
		c.JSON(http.StatusOK, file)
		return
	}
	turn := c.Query("scope") == string(workspaceChangeQueryScopeTurn)
	workspace := c.Query("workspace")
	var current *models.Sandbox
	if live && !turn && h.Sbx != nil && len(scope.Repos) > 0 {
		current, _ = h.Sbx.WorkspaceForChanges(ctx, scope, workspace)
	}
	canRefresh := current != nil && current.Status == models.SandboxStatusRunning && !current.CleanupPending
	if c.Request.Method == http.MethodPost {
		if !canRefresh {
			writeWorkspaceChangesError(c, workspacechanges.ErrUnavailable)
			return
		}
		if err := h.Sbx.RefreshWorkspaceChanges(ctx, scope, current.Name); err != nil {
			writeWorkspaceChangesError(c, err)
			return
		}
		workspace = current.Name
	} else if canRefresh && workspace == "" {
		workspace = current.Name
	}
	view, err := h.Changes.List(ctx, scope, workspace, c.Query("turnId"), turn)
	if err != nil {
		writeWorkspaceChangesError(c, err)
		return
	}
	c.JSON(http.StatusOK, struct {
		workspacechanges.View
		CanRefresh bool `json:"canRefresh"`
	}{view, canRefresh})
}

func writeWorkspaceChangesError(c *gin.Context, err error) {
	switch {
	case errors.Is(err, gorm.ErrRecordNotFound):
		writeError(c, apperr.New(http.StatusNotFound, apperr.WorkspaceChangeNotFound, "workspace change not found", nil))
	case errors.Is(err, workspacechanges.ErrUnavailable):
		writeError(c, apperr.New(http.StatusConflict, apperr.WorkspaceUnavailable, "workspace is unavailable", nil))
	default:
		_ = c.Error(err)
		writeError(c, apperr.New(http.StatusServiceUnavailable, apperr.WorkspaceChangesUnavailable, "workspace changes unavailable", nil))
	}
}
