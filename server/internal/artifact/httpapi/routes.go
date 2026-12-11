package httpapi

import (
	"github.com/cocofhu/grasp/internal/artifact/httpapi/transport"
	"github.com/gin-gonic/gin"
)

// RegisterRunArtifacts mounts the artifact routes associated with a run.
func RegisterRunArtifacts(routes gin.IRoutes, config transport.Config) {
	h := &artifactRoutes{config}
	routes.GET("/runs/:id/artifacts", h.RunArtifacts)
	routes.GET("/runs/:id/artifacts/pack", h.PackRunArtifacts)
	routes.PUT("/runs/:id/artifacts/:name", withWriteAccess(config.RunWrite, h.SaveRunArtifact)...)
}

// RegisterArtifactCatalog mounts the workspace artifact catalog routes.
func RegisterArtifactCatalog(routes gin.IRoutes, config transport.Config) {
	h := &artifactRoutes{config}
	routes.GET("/artifacts", h.ListArtifacts)
	routes.GET("/artifacts/tree", h.ArtifactTree)
	routes.GET("/artifacts/:id/content", h.ArtifactContent)
	routes.GET("/artifacts/:id/versions", h.ArtifactVersions)
	routes.GET("/artifacts/:id/versions/:rev/content", h.ArtifactVersionContent)
	routes.GET("/artifacts/:id/download", h.DownloadArtifact)
	routes.HEAD("/artifacts/:id/download", h.DownloadArtifact)
	routes.GET("/artifacts/:id/raw", h.ArtifactRaw)
	routes.HEAD("/artifacts/:id/raw", h.ArtifactRaw)
	routes.DELETE("/artifacts/:id", withWriteAccess(config.ArtifactWrite, h.DeleteArtifact)...)
}

func withWriteAccess(access, endpoint gin.HandlerFunc) []gin.HandlerFunc {
	if access == nil {
		return []gin.HandlerFunc{endpoint}
	}
	return []gin.HandlerFunc{access, endpoint}
}
