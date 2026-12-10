// Package httpapi writes the shared Run and Solo workspace changes responses.
package httpapi

import (
	"context"
	"errors"
	"net/http"

	"github.com/cocofhu/grasp/internal/apperr"
	"github.com/cocofhu/grasp/internal/workspacechanges/api"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

const turnQueryScope = "turn"

type Options struct {
	Reader           api.Reader
	CurrentWorkspace func(ctx context.Context, scope api.Scope, workspace string) (name string, canRefresh bool)
	Refresh          func(ctx context.Context, scope api.Scope, workspace string) error
	WriteError       func(*gin.Context, error)
}

func Serve(c *gin.Context, scope api.Scope, live bool, opts Options) {
	if opts.Reader == nil {
		opts.WriteError(c, unavailable())
		return
	}
	c.Header("Cache-Control", "private, no-store")
	ctx := c.Request.Context()
	if id := c.Param("snapshotId"); id != "" {
		file, err := opts.Reader.File(ctx, scope.Kind, scope.OwnerID, id, c.Param("fileId"))
		if err != nil {
			writeLookupError(c, err, opts.WriteError)
			return
		}
		c.JSON(http.StatusOK, file)
		return
	}
	turn := c.Query("scope") == turnQueryScope
	workspace := c.Query("workspace")
	var current string
	var canRefresh bool
	if live && !turn && opts.CurrentWorkspace != nil && len(scope.Repos) > 0 {
		current, canRefresh = opts.CurrentWorkspace(ctx, scope, workspace)
	}
	if c.Request.Method == http.MethodPost {
		if !canRefresh {
			opts.WriteError(c, api.ErrUnavailable)
			return
		}
		if err := opts.Refresh(ctx, scope, current); err != nil {
			writeLookupError(c, err, opts.WriteError)
			return
		}
		workspace = current
	} else if canRefresh && workspace == "" {
		workspace = current
	}
	view, err := opts.Reader.List(ctx, scope, workspace, c.Query("turnId"), turn)
	if err != nil {
		writeLookupError(c, err, opts.WriteError)
		return
	}
	c.JSON(http.StatusOK, struct {
		api.View
		CanRefresh bool `json:"canRefresh"`
	}{view, canRefresh})
}

func unavailable() *apperr.Error {
	return apperr.New(http.StatusServiceUnavailable, apperr.WorkspaceChangesUnavailable, "workspace changes unavailable", nil)
}

func writeLookupError(c *gin.Context, err error, writeError func(*gin.Context, error)) {
	var failure *apperr.Error
	if errors.As(err, &failure) {
		if failure.Code == apperr.WorkspaceChangesUnavailable {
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
		writeError(c, apperr.New(http.StatusNotFound, apperr.WorkspaceChangeNotFound, "workspace change not found", nil))
		return
	}
	_ = c.Error(err)
	writeError(c, unavailable())
}
