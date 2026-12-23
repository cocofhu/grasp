// Package httpapi serves comparisons for one authorized directory.
package httpapi

import (
	"errors"
	"net/http"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"

	apperr "github.com/cocofhu/grasp/kernel/errors"
	changesapi "github.com/cocofhu/grasp/plugins/projects/workspaces/api/changes"
	workspacechangescodes "github.com/cocofhu/grasp/plugins/workspace-changes/api/errcodes"
)

func Serve(c *gin.Context, opts *changesapi.Access, writeError func(*gin.Context, error)) {
	scope, live := opts.Scope, opts.Live
	if opts.Reader == nil {
		writeError(c, unavailable())
		return
	}
	c.Header("Cache-Control", "private, no-store")
	ctx := c.Request.Context()
	if id := c.Param("snapshotId"); id != "" {
		file, err := opts.Reader.File(ctx, scope.SpaceID, id, c.Param("fileId"))
		if err != nil {
			writeLookupError(c, err, writeError)
			return
		}
		c.JSON(http.StatusOK, file)
		return
	}
	if c.Query("scope") != "" || c.Query("turnId") != "" {
		writeError(c, changesapi.ErrUnavailable)
		return
	}
	workspace := c.Query("workspace")
	var current string
	var canRefresh bool
	if live && opts.CurrentWorkspace != nil && len(scope.Repos) > 0 {
		current, canRefresh = opts.CurrentWorkspace(ctx, scope, workspace)
	}
	if c.Request.Method == http.MethodPost {
		if !canRefresh {
			writeError(c, changesapi.ErrUnavailable)
			return
		}
		if err := opts.Refresh(ctx, scope, current); err != nil {
			writeLookupError(c, err, writeError)
			return
		}
		workspace = current
	} else if canRefresh && workspace == "" {
		workspace = current
	}
	view, err := opts.Reader.List(ctx, scope, workspace)
	if err != nil {
		writeLookupError(c, err, writeError)
		return
	}
	c.JSON(http.StatusOK, struct {
		changesapi.View
		CanRefresh bool `json:"canRefresh"`
	}{view, canRefresh})
}

func unavailable() *apperr.Error {
	return apperr.New(http.StatusServiceUnavailable, workspacechangescodes.WorkspaceChangesUnavailable, "workspace changes unavailable", nil)
}

func writeLookupError(c *gin.Context, err error, writeError func(*gin.Context, error)) {
	var failure *apperr.Error
	if errors.As(err, &failure) {
		if failure.Code == workspacechangescodes.WorkspaceChangesUnavailable {
			if cause := failure.Unwrap(); cause != nil {
				_ = c.Error(cause)
			}
			writeError(c, unavailable())
			return
		}
		writeError(c, failure)
		return
	}
	if errors.Is(err, gorm.ErrRecordNotFound) {
		writeError(c, apperr.New(http.StatusNotFound, workspacechangescodes.WorkspaceChangeNotFound, "workspace change not found", nil))
		return
	}
	_ = c.Error(err)
	writeError(c, unavailable())
}
