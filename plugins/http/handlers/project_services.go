package handlers

import (
	"context"
	"errors"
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

// sandboxExecutionOwner checks a live project grant without conferring any
// owner privileges on other endpoints. Read-only membership is insufficient.
func (h *Handlers) sandboxExecutionOwner(ctx context.Context, actor, project string) (string, bool) {
	roster, ok := h.Projects.(interface {
		ExecutionOwner(context.Context, string, string) (string, error)
	})
	if !ok || actor == "" || project == "" {
		return "", false
	}
	owner, err := roster.ExecutionOwner(ctx, actor, project)
	return owner, err == nil && owner != ""
}

func (h *Handlers) projectServices(c *gin.Context) {
	actor, ok := h.sessionUser(c)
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
	owner, ok := h.sandboxExecutionOwner(ctx, actor, id)
	if !ok {
		projectAbsent(c)
		return
	}
	shared := owner != actor
	c.Header("Cache-Control", "private, no-store")
	if c.Request.Method == http.MethodGet {
		rows, err := provider.ProjectServices(ctx, id)
		if err != nil {
			projectAbsent(c)
			return
		}
		if shared {
			rows = sharedProjectServices(rows)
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
	// Only the owner publishes definitions. A member can run the exact
	// stored revision. Neither a supplied command nor a supplied actor is trusted.
	in.Actor = actor
	if shared {
		// Reading the body may have blocked since the first check.
		if current, allowed := h.sandboxExecutionOwner(ctx, actor, id); !allowed || current != owner {
			projectAbsent(c)
			return
		}
		switch in.Action {
		case sandboxapi.ServiceStart, sandboxapi.ServiceStop, sandboxapi.ServiceStatus, sandboxapi.ServiceLogs:
			in.Service.Command, in.Service.EnvironmentRef = "", ""
		default:
			projectAbsent(c)
			return
		}
	}
	reply, err := provider.ProjectService(ctx, owner, id, in, h.serviceRepoResolver(ctx, actor, owner, id))
	if errors.Is(err, sandboxapi.ErrServiceNotShared) {
		projectAbsent(c)
		return
	}
	if err != nil {
		writeError(c, apperr.New(http.StatusConflict, apperr.RequestConflict, "service changed or unavailable", nil))
		return
	}
	if shared {
		if current, allowed := h.sandboxExecutionOwner(ctx, actor, id); !allowed || current != owner {
			projectAbsent(c)
			return
		}
		if !reply.Service.Shared {
			projectAbsent(c)
			return
		}
		// An owner may unpublish a definition while the Runner returns a
		// page of output. Recheck that exact revision before disclosing it.
		if in.Action == sandboxapi.ServiceLogs && !sharedServiceRevision(ctx, provider, id, reply.Service) {
			projectAbsent(c)
			return
		}
		reply.Service.Command, reply.Service.EnvironmentRef = "", ""
	}
	c.JSON(http.StatusOK, reply)
}

func sharedProjectServices(rows []sandboxapi.ProjectService) []sandboxapi.ProjectService {
	visible := make([]sandboxapi.ProjectService, 0, len(rows))
	for _, row := range rows {
		if row.Shared {
			row.Command, row.EnvironmentRef = "", ""
			visible = append(visible, row)
		}
	}
	return visible
}

func (h *Handlers) serviceRepoResolver(ctx context.Context, actor, owner, id string) func(string, string) (string, error) {
	return func(space, repo string) (string, error) {
		loc, err := h.Projects.Resolve(ctx, actor, id, space)
		if err == nil && loc.Ready && loc.ProjectOwner == owner && loc.ProjectID == id && loc.SpaceID == space {
			for _, r := range loc.SpaceRepos {
				if r.RepositoryID == repo && r.RepoDirName != "" {
					return path.Join(loc.Dir, r.RepoDirName), nil
				}
			}
		}
		return "", apperr.New(http.StatusConflict, apperr.RequestConflict, "workspace unavailable", nil)
	}
}

func sharedServiceRevision(ctx context.Context, provider projectServiceProvider, id string, service sandboxapi.ProjectService) bool {
	rows, err := provider.ProjectServices(ctx, id)
	if err != nil {
		return false
	}
	for _, row := range rows {
		if row.ID == service.ID && row.Shared && row.Revision == service.Revision {
			return true
		}
	}
	return false
}
