package httpapi

import (
	"github.com/gin-gonic/gin"

	transport "github.com/cocofhu/grasp/plugins/http/artifacts"
)

// RegisterSessionArtifacts is mounted on the session router group.
func RegisterSessionArtifacts(session gin.IRoutes, config transport.Config) {
	h := &artifactRoutes{config}
	session.GET("/artifacts", h.SessionArtifacts)
	session.GET("/artifacts/pack", h.PackSessionArtifacts)
}

// RegisterEmbeddedArtifacts relies on the embed group's session authorization.
func RegisterEmbeddedArtifacts(group gin.IRoutes, config transport.Config) {
	h := &artifactRoutes{config}
	group.GET("/artifacts", h.EmbeddedArtifacts)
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
