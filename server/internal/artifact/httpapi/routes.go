package httpapi

import (
	"github.com/gin-gonic/gin"

	"github.com/cocofhu/grasp/internal/artifact/httpapi/transport"
)

// RegisterSessionArtifacts is mounted on the session router group.
func RegisterSessionArtifacts(session gin.IRoutes, config transport.Config) {
	h := &artifactRoutes{config}
	session.GET("/artifacts", h.SessionArtifacts)
	session.GET("/artifacts/pack", h.PackSessionArtifacts)
}

func RegisterArtifactCatalog(routes gin.IRoutes, config transport.Config) {
	h := &artifactRoutes{config}
	routes.GET("/artifacts", h.ListArtifacts)
	routes.GET("/artifacts/:id/content", h.authorize, h.ArtifactContent)
	routes.GET("/artifacts/:id/versions", h.authorize, h.ArtifactVersions)
	routes.GET("/artifacts/:id/versions/:rev/content", h.authorize, h.ArtifactVersionContent)
	routes.GET("/artifacts/:id/download", h.authorize, h.DownloadArtifact)
	routes.HEAD("/artifacts/:id/download", h.authorize, h.DownloadArtifact)
	routes.GET("/artifacts/:id/raw", h.authorize, h.ArtifactRaw)
	routes.HEAD("/artifacts/:id/raw", h.authorize, h.ArtifactRaw)
	routes.DELETE("/artifacts/:id", h.authorize, h.DeleteArtifact)
}
