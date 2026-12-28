// Package routes binds comparisons to the authenticated conversation group.
package routes

import (
	"github.com/gin-gonic/gin"

	conversationapi "github.com/cocofhu/grasp/plugins/conversation/records/api"
	"github.com/cocofhu/grasp/plugins/http/mount"
	changesapi "github.com/cocofhu/grasp/plugins/projects/workspaces/api/changes"
	"github.com/cocofhu/grasp/plugins/workspace-changes/httpapi"
)

type Handlers interface {
	ConversationUser() func(*gin.Context) (string, bool)
	APIErrorWriter() func(*gin.Context, error)
}

type Project interface {
	WorkspaceAccess() (func(id, user string) (conversationapi.SessionRecord, error), changesapi.Workspaces)
}

type Inputs struct {
	Project Project `cap:"agent-loop.project"`
	Reader  changesapi.Reader
}

func Mount(g mount.Groups, h Handlers, in Inputs) {
	cfg := httpapi.Config{User: h.ConversationUser(), WriteError: h.APIErrorWriter(), Reader: in.Reader}
	if in.Project != nil {
		cfg.SessionRecord, cfg.Workspaces = in.Project.WorkspaceAccess()
	}
	g.Conversation.GET("/changes", cfg.List)
	g.Conversation.POST("/changes/refresh", cfg.Refresh)
	g.Conversation.GET("/changes/:snapshotId/files/:fileId", cfg.File)
}
