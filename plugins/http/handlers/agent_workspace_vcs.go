package handlers

import (
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"

	apperr "github.com/cocofhu/grasp/kernel/errors"
	agentcodes "github.com/cocofhu/grasp/plugins/agent/api/errcodes"
	auth "github.com/cocofhu/grasp/plugins/identity/accounts/httpapi"
)

func sessionUsername(c *gin.Context) string {
	if sess, ok := auth.GetSession(c); ok {
		return strings.TrimSpace(sess.Username)
	}
	return "studio"
}

// ListAgentWorkspaceRevisions handles GET /api/agents/:name/workspace/revisions
func (h *Handlers) ListAgentWorkspaceRevisions(c *gin.Context) {
	name := c.Param("name")
	if _, ok := h.Agents.Get(name); !ok {
		writeError(c, apperr.New(http.StatusNotFound, agentcodes.AgentNotFound, "agent not found", map[string]any{"agent": c.Param("name")}))
		return
	}
	revs, err := h.AgentWorkspace.ListRevisions(name, 100)
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"revisions": revs})
}

// GetAgentWorkspaceRevisionDiff handles GET /api/agents/:name/workspace/revisions/:sha/diff
func (h *Handlers) GetAgentWorkspaceRevisionDiff(c *gin.Context) {
	name := c.Param("name")
	sha := c.Param("sha")
	if _, ok := h.Agents.Get(name); !ok {
		writeError(c, apperr.New(http.StatusNotFound, agentcodes.AgentNotFound, "agent not found", map[string]any{"agent": c.Param("name")}))
		return
	}
	diff, err := h.AgentWorkspace.DiffRevision(name, sha)
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"sha": sha, "diff": diff})
}

type restoreWorkspaceBody struct {
	Reason string `json:"reason"`
}

// RestoreAgentWorkspaceRevision handles POST /api/agents/:name/workspace/revisions/:sha/restore
func (h *Handlers) RestoreAgentWorkspaceRevision(c *gin.Context) {
	name := c.Param("name")
	sha := c.Param("sha")
	if _, ok := h.Agents.Get(name); !ok {
		writeError(c, apperr.New(http.StatusNotFound, agentcodes.AgentNotFound, "agent not found", map[string]any{"agent": c.Param("name")}))
		return
	}
	var b restoreWorkspaceBody
	if err := c.ShouldBindJSON(&b); err != nil {
		writeError(c, errInvalidRequestBody)
		return
	}
	newSha, err := h.AgentWorkspace.RestoreWorkspaceVcs(name, sha, sessionUsername(c), strings.TrimSpace(b.Reason))
	if err != nil {
		writeError(c, err)
		return
	}
	a, _ := h.Agents.Get(name)
	c.JSON(http.StatusOK, gin.H{"status": "restored", "sha": newSha, "agent": a})
}
