// Package httpapi serves comparisons for one authorized directory.
package httpapi

import (
	"context"
	"errors"
	"net/http"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"

	apperr "github.com/cocofhu/grasp/kernel/errors"
	changesapi "github.com/cocofhu/grasp/plugins/projects/workspaces/api/changes"
	workspacechangescodes "github.com/cocofhu/grasp/plugins/workspace-changes/api/errcodes"
)

func Serve(c *gin.Context, opts *changesapi.Access, writeError func(*gin.Context, error)) {
	scope := opts.Scope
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
	open, err := currentCheckout(ctx, opts, workspace)
	if c.Request.Method == http.MethodPost {
		if err == nil {
			err = refresh(ctx, scope, open)
		}
		if err != nil {
			writeLookupError(c, err, writeError)
			return
		}
	}
	if open != nil {
		workspace = scope.SpaceID
	}
	view, err := opts.Reader.List(ctx, scope, workspace)
	if err != nil {
		writeLookupError(c, err, writeError)
		return
	}
	c.JSON(http.StatusOK, struct {
		changesapi.View
		CanRefresh bool `json:"canRefresh"`
	}{view, open != nil})
}

// Historical snapshots remain readable when the live guest is unavailable.
func currentCheckout(ctx context.Context, opts *changesapi.Access, workspace string) (changesapi.OpenCheckout, error) {
	if !opts.Live || opts.Workspace == nil || len(opts.Scope.Repos) == 0 {
		return nil, changesapi.ErrUnavailable
	}
	return opts.Workspace(ctx, opts.Scope, workspace)
}

func refresh(ctx context.Context, scope changesapi.Scope, open changesapi.OpenCheckout) error {
	if open == nil {
		return changesapi.ErrUnavailable
	}
	snapshot, err := open()
	if err != nil {
		return err
	}
	return snapshot.Refresh(ctx, scope)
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
