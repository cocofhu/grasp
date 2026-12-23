// Package routes owns the projects HTTP endpoints.
package routes

import (
	repositoryapi "github.com/cocofhu/grasp/plugins/projects/repositories/api"
	repositoryhttp "github.com/cocofhu/grasp/plugins/projects/repositories/httpapi"
	"github.com/gin-gonic/gin"
)

type Groups interface {
	Authenticated() *gin.RouterGroup
}
type Handlers interface {
	RegisterProjects(gin.IRoutes)
	RepositoryRoutes() repositoryhttp.Config
}
type Inputs struct {
	Repositories repositoryapi.Repositories `cap:"projects.repositories"`
}

func Mount(g Groups, h Handlers, in Inputs) {
	api := g.Authenticated()
	h.RegisterProjects(api)
	catalog := h.RepositoryRoutes()
	if in.Repositories != nil {
		catalog.Repositories = func() repositoryapi.Repositories { return in.Repositories }
	}
	api.GET("/repositories", catalog.ListRepositories)
	api.POST("/repositories", catalog.CreateRepository)
	api.GET("/repositories/:id", catalog.GetRepository)
	api.PUT("/repositories/:id", catalog.UpdateRepository)
	api.DELETE("/repositories/:id", catalog.DeleteRepository)
}
