package projects

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"

	apperr "github.com/cocofhu/grasp/kernel/errors"
	"github.com/cocofhu/grasp/plugins/projects/workspaces/api"
	"github.com/cocofhu/grasp/plugins/projects/workspaces/api/projectstate"
)

// Register mounts authenticated account operations under the server's API
// group. Destructive choices require an explicit request to the delete route.
func (s *Service) Register(routes gin.IRoutes, user func(*gin.Context) (string, bool), writeError func(*gin.Context, error)) {
	auth := func(handler action) gin.HandlerFunc {
		return func(c *gin.Context) {
			name, ok := user(c)
			if !ok || strings.TrimSpace(name) == "" {
				writeError(c, unauthorized())
				return
			}
			result, err := handler(c, name)
			if err != nil {
				writeError(c, err)
				return
			}
			c.JSON(http.StatusOK, result)
		}
	}
	routes.GET("/projects", auth(func(c *gin.Context, user string) (any, error) {
		var result struct {
			Projects []api.Project     `json:"projects"`
			Creation *creationProgress `json:"creation,omitempty"`
		}
		if id, ok := c.GetQuery("creationRequestId"); ok {
			c.Header("Cache-Control", "no-store")
			progress, err := s.creationProgress(c.Request.Context(), user, id)
			result.Projects, result.Creation = []api.Project{}, &progress
			return result, err
		}
		projects, err := s.List(c.Request.Context(), user)
		result.Projects = projects
		return result, err
	}))
	routes.GET("/projects/shared", auth(func(c *gin.Context, user string) (any, error) {
		return s.SharedProjects(c.Request.Context(), user)
	}))
	routes.GET("/projects/archives", auth(func(c *gin.Context, user string) (any, error) { return s.Archives(c.Request.Context(), user) }))
	routes.POST("/projects/:projectId/lifecycle", auth(post(s.Lifecycle)))
	const membership = "/projects/:projectId/members"
	routes.GET(membership, auth(func(c *gin.Context, user string) (any, error) {
		return s.Members(c.Request.Context(), user, c.Param("projectId"))
	}))
	routes.POST(membership, auth(post(s.ChangeMember)))
	routes.POST("/projects", auth(post(func(ctx context.Context, user, _, _ string, in api.ProjectInput) (api.Project, error) {
		return s.CreateProject(ctx, user, in)
	})))
	routes.PATCH("/projects/:projectId", auth(post(func(ctx context.Context, user, projectID, _ string, in projectstate.RenameInput) (api.Project, error) {
		return s.RenameProject(ctx, user, projectID, in)
	})))
	routes.PATCH("/projects/:projectId/icon", auth(post(func(ctx context.Context, user, projectID, _ string, in api.ProjectIcon) (api.Project, error) {
		return s.SetIcon(ctx, user, projectID, in)
	})))
	routes.PATCH("/projects/:projectId/setup", auth(post(func(ctx context.Context, user, projectID, _ string, in api.SetupConfig) (api.Project, error) {
		return s.ConfigureSetup(ctx, user, projectID, in)
	})))
	routes.POST("/projects/:projectId/repositories", auth(post(s.AddRepository)))
	const spaces = "/projects/:projectId/spaces"
	routes.POST(spaces, auth(post(func(ctx context.Context, user, projectID, _ string, in api.SpaceInput) (api.Space, error) {
		return s.CreateSpace(ctx, user, projectID, in)
	})))
	routes.PATCH(spaces+"/:spaceId", auth(post(s.RenameSpace)))
	routes.POST(spaces+"/:spaceId/retry", auth(post(s.Retry)))
	routes.POST(spaces+"/:spaceId/setup", auth(post(s.RetrySetup)))
	routes.GET(spaces+"/:spaceId/removal-preview", auth(func(c *gin.Context, user string) (any, error) {
		return s.RemovalPreview(c.Request.Context(), user, c.Param("projectId"), c.Param("spaceId"))
	}))
	routes.POST(spaces+"/:spaceId/delete", auth(post(s.DeleteSpace)))
	routes.POST(spaces+"/:spaceId/review", auth(post(s.Review)))
	routes.POST(spaces+"/:spaceId/merge", auth(post(s.Merge)))
}

type action func(*gin.Context, string) (any, error)

type creationProgress struct {
	ProjectID          string   `json:"projectId,omitempty"`
	ActiveRepositoryID string   `json:"activeRepositoryId,omitempty"`
	Ready              []string `json:"ready,omitempty"`
	Failed             []string `json:"failed,omitempty"`
}

// A slow initial checkout publishes each result before the POST returns.
// An unpublished request and one belonging to someone else look identical.
func (s *Service) creationProgress(ctx context.Context, user, id string) (creationProgress, error) {
	var result creationProgress
	if parsed, err := uuid.Parse(id); err != nil || parsed == uuid.Nil || parsed.String() != id {
		return result, invalid("expected request UUID")
	}
	project, found, err := s.store.Existing(ctx, user, id)
	if err != nil || !found {
		return result, err
	}
	root, err := s.space(ctx, project, project.DefaultSpaceID)
	if err != nil {
		return result, err
	}
	result.ProjectID = project.ID
	if root.CheckoutRepoID != "" {
		now, err := s.store.Now(ctx)
		if err != nil {
			return result, err
		}
		if root.CheckoutUntil > now.Unix() {
			result.ActiveRepositoryID = root.CheckoutRepoID
		}
	}
	for _, repo := range root.Repos {
		if repo.Ready {
			result.Ready = append(result.Ready, repo.RepositoryID)
		} else if repo.Error != "" {
			result.Failed = append(result.Failed, repo.RepositoryID)
		}
	}
	return result, nil
}

func post[In, Out any](fn func(context.Context, string, string, string, In) (Out, error)) action {
	return func(c *gin.Context, user string) (any, error) {
		var in *In
		d := json.NewDecoder(http.MaxBytesReader(c.Writer, c.Request.Body, 1<<20))
		d.DisallowUnknownFields()
		if err := d.Decode(&in); err != nil || in == nil || d.Decode(new(any)) != io.EOF {
			return nil, apperr.New(http.StatusBadRequest, apperr.InvalidRequestBody, "invalid project request", nil)
		}
		return fn(c.Request.Context(), user, c.Param("projectId"), c.Param("spaceId"), *in)
	}
}
