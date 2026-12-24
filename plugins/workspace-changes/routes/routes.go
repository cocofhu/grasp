// Package routes binds comparisons to the authenticated conversation group.
package routes

import (
	"github.com/gin-gonic/gin"

	"github.com/cocofhu/grasp/plugins/http/mount"
	changesapi "github.com/cocofhu/grasp/plugins/projects/workspaces/api/changes"
	"github.com/cocofhu/grasp/plugins/workspace-changes/httpapi"
)

type Handlers interface {
	ResolveWorkspaceChanges(*gin.Context) (*changesapi.Access, func(*gin.Context, error))
}

func Mount(g mount.Groups, h Handlers) {
	serve := func(c *gin.Context) {
		if access, writeError := h.ResolveWorkspaceChanges(c); access != nil {
			httpapi.Serve(c, access, writeError)
		}
	}
	g.Conversation.GET("/changes", serve)
	g.Conversation.POST("/changes/refresh", serve)
	g.Conversation.GET("/changes/:snapshotId/files/:fileId", serve)
}
