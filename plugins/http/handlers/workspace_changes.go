package handlers

import (
	"github.com/gin-gonic/gin"

	changesapi "github.com/cocofhu/grasp/plugins/projects/workspaces/api/changes"
	"github.com/cocofhu/grasp/plugins/projects/workspaces/api/changes/capture"
)

func (h *Handlers) ResolveWorkspaceChanges(c *gin.Context) (*changesapi.Access, func(*gin.Context, error)) {
	user, ok := h.conversationReady(c)
	if !ok {
		return nil, nil
	}
	session, err := h.Conversation.SessionRecord(c.Param("id"), user)
	if err != nil {
		writeError(c, err)
		return nil, nil
	}
	opts := &changesapi.Access{Scope: capture.SpaceScope(session.SpaceID, session.ID, session.Repos), Live: !session.WorkspaceDeleted, Reader: h.Changes}
	if sbx := h.Sbx; sbx != nil {
		opts.Workspace = sbx.WorkspaceForChanges
	}
	return opts, writeError
}
