package httpapi

import (
	"context"

	"github.com/gin-gonic/gin"

	conversationapi "github.com/cocofhu/grasp/plugins/conversation/records/api"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/attachments"
)

// The page can manage owned grants and read as a session. Assistant turn
// operations and file creation are not part of the HTTP contract.
type pageStore interface {
	attachments.Catalog
	attachments.Files
	attachments.ShareManager
	attachments.SessionReader
	ArtifactSession(context.Context, string) (string, bool, error)
	DeleteByID(ctx context.Context, id string) error
}

// Config binds the selected store to the shared HTTP authorization and response helpers.
type Config struct {
	Artifacts  pageStore
	User       func(*gin.Context) (string, bool)
	Session    func(*gin.Context, string) (conversationapi.SessionRecord, bool)
	Page       func(*gin.Context) (page, size int, ok bool)
	Envelope   func(items any, total, page, size int) gin.H
	WriteError func(*gin.Context, error)
}

// RegisterSessionArtifacts is mounted on the session router group.
func RegisterSessionArtifacts(session gin.IRoutes, h Config) {
	session.GET("/artifacts", h.SessionArtifacts)
	session.GET("/artifacts/pack", h.PackSessionArtifacts)
	const version = "/artifacts/:artifactId/versions/:rev"
	session.GET("/artifacts/:artifactId/versions", h.sessionVersions)
	session.GET(version+"/download", h.sessionDownload)
	session.HEAD(version+"/download", h.sessionDownload)
	session.GET(version+"/shares", h.shares)
	session.PUT(version+"/shares/:target", h.shares)
	session.DELETE(version+"/shares/:target", h.shares)
}

// RegisterEmbeddedArtifacts relies on the embed group's session authorization.
func RegisterEmbeddedArtifacts(group gin.IRoutes, h Config) {
	group.GET("/artifacts", h.EmbeddedArtifacts)
}

func RegisterArtifactCatalog(routes gin.IRoutes, h Config) {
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
