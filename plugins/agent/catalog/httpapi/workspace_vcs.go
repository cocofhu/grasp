package httpapi

import (
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"

	apperr "github.com/cocofhu/grasp/kernel/errors"
	agentcodes "github.com/cocofhu/grasp/plugins/agent/api/errcodes"
)

// ListAgentWorkspaceRevisions handles GET /api/agents/:name/workspace/revisions
func (h Config) ListAgentWorkspaceRevisions(c *gin.Context) {
	name := c.Param("name")
	if _, ok := h.Agents().Get(name); !ok {
		h.WriteError(c, apperr.New(http.StatusNotFound, agentcodes.AgentNotFound, "agent not found", map[string]any{"agent": c.Param("name")}))
		return
	}
	revs, err := h.AgentWorkspace().ListRevisions(name, 100)
	if err != nil {
		h.WriteError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"revisions": revs})
}

// GetAgentWorkspaceRevisionDiff handles GET /api/agents/:name/workspace/revisions/:sha/diff
func (h Config) GetAgentWorkspaceRevisionDiff(c *gin.Context) {
	name := c.Param("name")
	sha := c.Param("sha")
	if _, ok := h.Agents().Get(name); !ok {
		h.WriteError(c, apperr.New(http.StatusNotFound, agentcodes.AgentNotFound, "agent not found", map[string]any{"agent": c.Param("name")}))
		return
	}
	diff, err := h.AgentWorkspace().DiffRevision(name, sha)
	if err != nil {
		h.WriteError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"sha": sha, "diff": diff})
}

type restoreWorkspaceBody struct {
	Reason string `json:"reason"`
}

// RestoreAgentWorkspaceRevision handles POST /api/agents/:name/workspace/revisions/:sha/restore
func (h Config) RestoreAgentWorkspaceRevision(c *gin.Context) {
	name := c.Param("name")
	sha := c.Param("sha")
	if _, ok := h.Agents().Get(name); !ok {
		h.WriteError(c, apperr.New(http.StatusNotFound, agentcodes.AgentNotFound, "agent not found", map[string]any{"agent": c.Param("name")}))
		return
	}
	var b restoreWorkspaceBody
	if err := c.ShouldBindJSON(&b); err != nil {
		h.WriteError(c, h.InvalidBody)
		return
	}
	newSha, err := h.AgentWorkspace().RestoreWorkspaceVcs(name, sha, h.Username(c), strings.TrimSpace(b.Reason))
	if err != nil {
		h.WriteError(c, err)
		return
	}
	a, _ := h.Agents().Get(name)
	c.JSON(http.StatusOK, gin.H{"status": "restored", "sha": newSha, "agent": a})
}
