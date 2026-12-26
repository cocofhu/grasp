package handlers

import (
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"

	apperr "github.com/cocofhu/grasp/kernel/errors"
	agentapi "github.com/cocofhu/grasp/plugins/agent/catalog/api"
	"github.com/cocofhu/grasp/plugins/agent/catalog/api/profile"
	cataloghttp "github.com/cocofhu/grasp/plugins/agent/catalog/httpapi"
	httpcodes "github.com/cocofhu/grasp/plugins/http/api/errcodes"
	auth "github.com/cocofhu/grasp/plugins/identity/accounts/httpapi"
)

func sessionUsername(c *gin.Context) string {
	if sess, ok := auth.GetSession(c); ok {
		return strings.TrimSpace(sess.Username)
	}
	return "studio"
}

func (h *Handlers) CatalogRoutes() cataloghttp.Config {
	return cataloghttp.Config{
		Agents:         func() agentapi.Profiles { return h.Agents },
		AgentWorkspace: func() agentapi.Workspace { return h.AgentWorkspace },
		Username:       sessionUsername,
		WriteError:     writeError, WriteErrorStatus: writeErrorStatus, InvalidBody: errInvalidRequestBody,
		FileRequired: apperr.New(http.StatusBadRequest, httpcodes.UploadFileRequired, "file is required", nil),
	}
}

// ListMCPPresets handles GET /api/mcp-presets: the built-in MCP templates the
// MCP tab offers as quick-add entries.
func (h *Handlers) ListMCPPresets(c *gin.Context) {
	c.JSON(http.StatusOK, gin.H{"presets": profile.MCPPresets()})
}
