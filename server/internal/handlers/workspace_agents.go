package handlers

import (
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"

	"github.com/cocofhu/grasp/internal/agentcatalog"
	agentapi "github.com/cocofhu/grasp/internal/agentcatalog/api"
	"github.com/cocofhu/grasp/internal/textutil"

	"github.com/cocofhu/grasp/internal/apperr"
	workspaceapi "github.com/cocofhu/grasp/internal/workspace/api"

	"github.com/gin-gonic/gin"
)

// workspaceForAgents loads the workspace for the workspace-level Agent endpoints.
func (h *Handlers) workspaceForAgents(c *gin.Context) (workspaceapi.Profile, bool) {
	if h.Workspace == nil || h.AgentWorkspace == nil {
		writeError(c, apperr.New(http.StatusInternalServerError, apperr.AgentServiceUnavailable, "agent service unavailable", nil))
		return workspaceapi.Profile{}, false
	}
	p, err := h.Workspace.Workspace()
	if err != nil {
		writeWorkspaceErr(c, err)
		return workspaceapi.Profile{}, false
	}
	return p, true
}

// ExportWorkspaceAgents streams a ZIP with every Agent.
func (h *Handlers) ExportWorkspaceAgents(c *gin.Context) {
	p, ok := h.workspaceForAgents(c)
	if !ok {
		return
	}
	raw, err := h.AgentWorkspace.ExportWorkspaceAgentsZIP()
	if err != nil {
		writeWorkspaceAgentsError(c, err)
		return
	}
	name := textutil.SanitizeDownloadFilename(p.Name)
	if name == "" {
		name = "workspace"
	}
	c.Header("Content-Type", "application/zip")
	c.Header("Content-Disposition", contentDispositionAttachment(name+"-agents.zip"))
	c.Data(http.StatusOK, "application/zip", raw)
}

// ImportWorkspaceAgents accepts a multipart workspace package and imports it atomically.
func (h *Handlers) ImportWorkspaceAgents(c *gin.Context) {
	if _, ok := h.workspaceForAgents(c); !ok {
		return
	}
	file, err := c.FormFile("file")
	if err != nil {
		writeError(c, apperr.New(http.StatusBadRequest, apperr.UploadFileRequired, "file is required", nil))
		return
	}
	mode := agentapi.ImportWorkspaceAgentsMode(strings.TrimSpace(c.PostForm("mode")))
	if mode == "" {
		mode = agentapi.ImportWorkspaceAgentsRename
	}
	f, err := file.Open()
	if err != nil {
		writeErrorStatus(c, http.StatusBadRequest, err)
		return
	}
	defer func() { _ = f.Close() }()
	raw, err := io.ReadAll(io.LimitReader(f, agentcatalog.WorkspaceAgentsBundleMaxBytes+1))
	if err != nil {
		writeErrorStatus(c, http.StatusBadRequest, err)
		return
	}
	if int64(len(raw)) > agentcatalog.WorkspaceAgentsBundleMaxBytes {
		writeError(c, agentcatalog.ErrWorkspaceBundleTooLarge)
		return
	}
	result, err := h.AgentWorkspace.ImportWorkspaceAgentsZIP(raw, mode)
	if err != nil {
		writeWorkspaceAgentsError(c, err)
		return
	}
	c.JSON(http.StatusOK, result)
}

func writeWorkspaceAgentsError(c *gin.Context, err error) {
	status := http.StatusInternalServerError
	switch {
	case errors.Is(err, agentcatalog.ErrWorkspaceImportMode),
		errors.Is(err, agentcatalog.ErrInvalidAgentName),
		errors.Is(err, agentcatalog.ErrInvalidAcpBackend):
		status = http.StatusBadRequest
	}
	writeErrorStatus(c, status, err)
}

// contentDispositionAttachment quotes filename and adds RFC 5987 filename*.
func contentDispositionAttachment(filename string) string {
	escaped := strings.ReplaceAll(filename, `\`, `\\`)
	escaped = strings.ReplaceAll(escaped, `"`, `\"`)
	var b strings.Builder
	for i := 0; i < len(filename); i++ {
		c := filename[i]
		if (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') ||
			c == '.' || c == '-' || c == '_' {
			b.WriteByte(c)
		} else {
			fmt.Fprintf(&b, "%%%02X", c)
		}
	}
	return fmt.Sprintf(`attachment; filename="%s"; filename*=UTF-8''%s`, escaped, b.String())
}
