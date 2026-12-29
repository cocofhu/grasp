package handlers

import (
	"context"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/gorilla/websocket"

	apperr "github.com/cocofhu/grasp/kernel/errors"
	sandboxcodes "github.com/cocofhu/grasp/plugins/sandbox/api/errcodes"
	sandboxapi "github.com/cocofhu/grasp/plugins/sandbox/records/api"
)

// The project query returns one shell target without disclosing the owner's
// inventory, diagnostic messages, activity times or connection details.
func (h *Handlers) listShellTarget(c *gin.Context, actor, project string) {
	ctx := c.Request.Context()
	owner, ok := h.sandboxExecutionOwner(ctx, actor, project)
	if !ok {
		projectAbsent(c)
		return
	}
	row, err := h.Sbx.ProjectShellTarget(ctx, owner, project)
	if err != nil {
		projectAbsent(c)
		return
	}
	result := []sandboxapi.View{}
	if row != nil {
		result = append(result, sandboxapi.View{ID: row.ID, ProjectID: project, Status: row.Status})
	}
	c.Header("Cache-Control", "private, no-store")
	c.JSON(http.StatusOK, result)
}

type terminalAccess struct {
	owner      string
	allocation string
	location   string
	renew      func(context.Context) bool
}

func (h *Handlers) terminalAccess(c *gin.Context, actor string, id uint) (terminalAccess, bool) {
	ctx := c.Request.Context()
	project, scoped := c.GetQuery("projectId")
	missing := func() (terminalAccess, bool) {
		writeError(c, apperr.New(http.StatusNotFound, sandboxcodes.SandboxNotFound, "sandbox not found", map[string]any{"sandbox": id}))
		return terminalAccess{}, false
	}
	if scoped && project == "" {
		return missing()
	}
	var location string
	if sessionID, bound := c.GetQuery("sessionId"); bound {
		row, ok := h.OwnedSession(c, sessionID)
		if !ok {
			return terminalAccess{}, false
		}
		if row.SandboxID != id || row.WorkspaceDeleted || row.WorkDir == "" || scoped && row.ProjectID != project {
			return missing()
		}
		location, project = row.WorkDir, row.ProjectID
	}
	// A standalone console still requires direct ownership. A saved chat or
	// explicit project scope must match the target, even for a common owner.
	if own, err := h.Sbx.ConnectionRecord(ctx, id, actor); err == nil && own != nil {
		if project != "" && own.ProjectID != project {
			return missing()
		}
		return terminalAccess{owner: actor, location: location}, true
	}
	owner, ok := h.sandboxExecutionOwner(ctx, actor, project)
	if !ok || owner == actor {
		return missing()
	}
	target, err := h.Sbx.ProjectShellTarget(ctx, owner, project)
	if err != nil || target == nil || !target.Running || target.ID != id || target.Name == "" {
		return missing()
	}
	return terminalAccess{owner: owner, allocation: target.Name, location: location, renew: func(parent context.Context) bool {
		check, cancel := context.WithTimeout(parent, 2*time.Second)
		defer cancel()
		current, allowed := h.sandboxExecutionOwner(check, actor, project)
		if !allowed || current != owner {
			return false
		}
		row, err := h.Sbx.ProjectShellTarget(check, owner, project)
		return err == nil && check.Err() == nil && row != nil && row.Running && row.ID == id && row.Name == target.Name
	}}, true
}

// Even a completely idle member shell must stop on revocation at another
// controller. Input also checks the current grant before every frame.
func (h *Handlers) renewTerminal(ctx context.Context, conn *websocket.Conn, renew func(context.Context) bool) {
	tick := h.tickers.NewTicker(3 * time.Second)
	defer tick.Stop()
	defer func() { _ = conn.Close() }()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.Done():
			return
		case <-tick.C:
			if !renew(ctx) {
				return
			}
		}
	}
}
