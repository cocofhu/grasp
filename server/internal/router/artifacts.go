package router

import (
	"github.com/cocofhu/grasp/internal/artifact/httpapi/transport"
	artifactHTTP "github.com/cocofhu/grasp/internal/artifact/httpapi"
	"github.com/gin-gonic/gin"
)

func registerRunArtifacts(routes gin.IRoutes, config transport.Config) {
	h := artifactHTTP.NewArtifactRoutes(config)
	routes.GET("/runs/:id/artifacts", h.RunArtifacts)
	routes.GET("/runs/:id/artifacts/pack", h.PackRunArtifacts)
	routes.PUT("/runs/:id/artifacts/:name", h.SaveRunArtifact)
}

func registerArtifactCatalog(routes gin.IRoutes, config transport.Config) {
	h := artifactHTTP.NewArtifactRoutes(config)
	routes.GET("/artifacts", h.ListArtifacts)
	routes.GET("/artifacts/tree", h.ArtifactTree)
	routes.GET("/artifacts/:id/content", h.ArtifactContent)
	routes.GET("/artifacts/:id/versions", h.ArtifactVersions)
	routes.GET("/artifacts/:id/versions/:rev/content", h.ArtifactVersionContent)
	routes.GET("/artifacts/:id/download", h.DownloadArtifact)
	routes.HEAD("/artifacts/:id/download", h.DownloadArtifact)
	routes.GET("/artifacts/:id/raw", h.ArtifactRaw)
	routes.HEAD("/artifacts/:id/raw", h.ArtifactRaw)
	routes.DELETE("/artifacts/:id", h.DeleteArtifact)
}
