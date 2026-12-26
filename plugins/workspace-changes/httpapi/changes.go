// Package httpapi serves comparisons for one authorized directory.
package httpapi

import (
	"context"
	"errors"
	"net/http"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"

	apperr "github.com/cocofhu/grasp/kernel/errors"
	conversationapi "github.com/cocofhu/grasp/plugins/conversation/records/api"
	changesapi "github.com/cocofhu/grasp/plugins/projects/workspaces/api/changes"
	"github.com/cocofhu/grasp/plugins/projects/workspaces/api/changes/capture"
	workspacechangescodes "github.com/cocofhu/grasp/plugins/workspace-changes/api/errcodes"
)

type Config struct {
	User          func(*gin.Context) (string, bool)
	WriteError    func(*gin.Context, error)
	SessionRecord func(id, user string) (conversationapi.SessionRecord, error)
	Workspaces    changesapi.Workspaces
	Reader        changesapi.Reader
}

func (cfg Config) ownedSession(c *gin.Context) *conversationapi.SessionRecord {
	user, ok := cfg.User(c)
	if !ok {
		return nil
	}
	if cfg.SessionRecord == nil {
		cfg.WriteError(c, unavailable())
		return nil
	}
	session, err := cfg.SessionRecord(c.Param("id"), user)
	if err != nil {
		cfg.WriteError(c, err)
		return nil
	}
	if cfg.Reader == nil {
		cfg.WriteError(c, unavailable())
		return nil
	}
	c.Header("Cache-Control", "private, no-store")
	return &session
}

func (cfg Config) File(c *gin.Context) {
	session := cfg.ownedSession(c)
	if session == nil {
		return
	}
	file, err := cfg.Reader.File(c.Request.Context(), session.SpaceID, c.Param("snapshotId"), c.Param("fileId"))
	if err != nil {
		cfg.writeLookupError(c, err)
		return
	}
	c.JSON(http.StatusOK, file)
}

func (cfg Config) List(c *gin.Context)    { cfg.view(c, false) }
func (cfg Config) Refresh(c *gin.Context) { cfg.view(c, true) }

func (cfg Config) view(c *gin.Context, refreshRequested bool) {
	session := cfg.ownedSession(c)
	if session == nil {
		return
	}
	if c.Query("scope") != "" || c.Query("turnId") != "" {
		cfg.WriteError(c, changesapi.ErrUnavailable)
		return
	}
	ctx := c.Request.Context()
	scope := capture.SpaceScope(session.SpaceID, session.ID, session.Repos)
	workspace := c.Query("workspace")
	open, err := cfg.currentCheckout(ctx, scope, session.WorkspaceDeleted, workspace)
	if refreshRequested {
		if err == nil {
			err = refresh(ctx, scope, open)
		}
		if err != nil {
			cfg.writeLookupError(c, err)
			return
		}
	}
	if open != nil {
		workspace = scope.SpaceID
	}
	view, err := cfg.Reader.List(ctx, scope, workspace)
	if err != nil {
		cfg.writeLookupError(c, err)
		return
	}
	c.JSON(http.StatusOK, struct {
		changesapi.View
		CanRefresh bool `json:"canRefresh"`
	}{view, open != nil})
}

// Historical snapshots remain readable when the live guest is unavailable.
func (cfg Config) currentCheckout(ctx context.Context, scope changesapi.Scope, deleted bool, workspace string) (changesapi.OpenCheckout, error) {
	if deleted || cfg.Workspaces == nil || len(scope.Repos) == 0 || (workspace != "" && workspace != scope.SpaceID) {
		return nil, changesapi.ErrUnavailable
	}
	return cfg.Workspaces.WorkspaceForChanges(ctx, scope, workspace)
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

func (cfg Config) writeLookupError(c *gin.Context, err error) {
	var failure *apperr.Error
	if errors.As(err, &failure) {
		if failure.Code == workspacechangescodes.WorkspaceChangesUnavailable {
			if cause := failure.Unwrap(); cause != nil {
				_ = c.Error(cause)
			}
			cfg.WriteError(c, unavailable())
			return
		}
		cfg.WriteError(c, failure)
		return
	}
	if errors.Is(err, gorm.ErrRecordNotFound) {
		cfg.WriteError(c, apperr.New(http.StatusNotFound, workspacechangescodes.WorkspaceChangeNotFound, "workspace change not found", nil))
		return
	}
	_ = c.Error(err)
	cfg.WriteError(c, unavailable())
}
