package handlers

import (
	"context"
	"net/http"
	"path"

	"github.com/gin-gonic/gin"

	apperr "github.com/cocofhu/grasp/kernel/errors"
	sandboxapi "github.com/cocofhu/grasp/plugins/sandbox/records/api"
)

type projectServiceProvider interface {
	ProjectServices(context.Context, string) ([]sandboxapi.ProjectService, error)
	ProjectService(context.Context, string, string, sandboxapi.ServiceInput, func(string, string) (string, error)) (sandboxapi.ServiceReply, error)
}

func (h *Handlers) projectServices(c *gin.Context) {
	user, ok := h.ownedProject(c)
	if !ok {
		return
	}
	provider, ok := h.Sbx.(projectServiceProvider)
	if !ok {
		projectAbsent(c)
		return
	}
	id := c.Param("projectId")
	ctx := c.Request.Context()
	c.Header("Cache-Control", "private, no-store")
	if c.Request.Method == http.MethodGet {
		rows, err := provider.ProjectServices(ctx, id)
		if err != nil {
			projectAbsent(c)
			return
		}
		c.JSON(http.StatusOK, rows)
		return
	}
	var in sandboxapi.ServiceInput
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 16384)
	if c.ShouldBindJSON(&in) != nil {
		writeError(c, apperr.New(http.StatusBadRequest, apperr.RequestInvalid, "invalid service request", nil))
		return
	}
	reply, err := provider.ProjectService(ctx, user, id, in, func(space, repo string) (string, error) {
		loc, err := h.Projects.Resolve(ctx, user, id, space)
		if err == nil && loc.Ready && loc.ProjectOwner == user && loc.SpaceID == space {
			for _, r := range loc.SpaceRepos {
				if r.RepositoryID == repo && r.RepoDirName != "" {
					return path.Join(loc.Dir, r.RepoDirName), nil
				}
			}
		}
		return "", apperr.New(http.StatusConflict, apperr.RequestConflict, "workspace unavailable", nil)
	})
	if err != nil {
		writeError(c, apperr.New(http.StatusConflict, apperr.RequestConflict, "service changed or unavailable", nil))
		return
	}
	c.JSON(http.StatusOK, reply)
}
