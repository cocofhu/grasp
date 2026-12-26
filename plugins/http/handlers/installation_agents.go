package handlers

import (
	"errors"
	"io"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"

	apperr "github.com/cocofhu/grasp/kernel/errors"
	agentcodes "github.com/cocofhu/grasp/plugins/agent/api/errcodes"
	agentapi "github.com/cocofhu/grasp/plugins/agent/catalog/api"
	"github.com/cocofhu/grasp/plugins/agent/catalog/api/profile"
	httpcodes "github.com/cocofhu/grasp/plugins/http/api/errcodes"
	"github.com/cocofhu/grasp/plugins/http/download"
	installationapi "github.com/cocofhu/grasp/plugins/identity/installation/api"
)

// installationForAgents loads the profile for the installation-level Agent endpoints.
func (h *Handlers) installationForAgents(c *gin.Context) (installationapi.Profile, bool) {
	if h.Installation == nil || h.AgentWorkspace == nil {
		writeError(c, apperr.New(http.StatusInternalServerError, agentcodes.AgentServiceUnavailable, "agent service unavailable", nil))
		return installationapi.Profile{}, false
	}
	p, err := h.Installation.Installation()
	if err != nil {
		writeInstallationErr(c, err)
		return installationapi.Profile{}, false
	}
	return p, true
}

// ExportInstallationAgents streams a ZIP with every Agent.
func (h *Handlers) ExportInstallationAgents(c *gin.Context) {
	p, ok := h.installationForAgents(c)
	if !ok {
		return
	}
	raw, err := h.AgentWorkspace.ExportInstallationAgentsZIP()
	if err != nil {
		writeInstallationAgentsError(c, err)
		return
	}
	name := download.SanitizeDownloadFilename(p.Name)
	if name == "" {
		name = "installation"
	}
	c.Header("Content-Type", "application/zip")
	c.Header("Content-Disposition", download.ContentDispositionAttachment(name+"-agents.zip"))
	c.Data(http.StatusOK, "application/zip", raw)
}

// ImportInstallationAgents accepts a multipart installation package and imports it atomically.
func (h *Handlers) ImportInstallationAgents(c *gin.Context) {
	if _, ok := h.installationForAgents(c); !ok {
		return
	}
	file, err := c.FormFile("file")
	if err != nil {
		writeError(c, apperr.New(http.StatusBadRequest, httpcodes.UploadFileRequired, "file is required", nil))
		return
	}
	mode := agentapi.ImportInstallationAgentsMode(strings.TrimSpace(c.PostForm("mode")))
	if mode == "" {
		mode = agentapi.ImportInstallationAgentsRename
	}
	f, err := file.Open()
	if err != nil {
		writeErrorStatus(c, http.StatusBadRequest, err)
		return
	}
	defer func() { _ = f.Close() }()
	raw, err := io.ReadAll(io.LimitReader(f, profile.InstallationAgentsBundleMaxBytes+1))
	if err != nil {
		writeErrorStatus(c, http.StatusBadRequest, err)
		return
	}
	if int64(len(raw)) > profile.InstallationAgentsBundleMaxBytes {
		writeError(c, profile.ErrInstallationBundleTooLarge)
		return
	}
	result, err := h.AgentWorkspace.ImportInstallationAgentsZIP(raw, mode)
	if err != nil {
		writeInstallationAgentsError(c, err)
		return
	}
	c.JSON(http.StatusOK, result)
}

func writeInstallationAgentsError(c *gin.Context, err error) {
	status := http.StatusInternalServerError
	switch {
	case errors.Is(err, profile.ErrInstallationImportMode),
		errors.Is(err, profile.ErrInvalidAgentName),
		errors.Is(err, profile.ErrInvalidAcpBackend):
		status = http.StatusBadRequest
	}
	writeErrorStatus(c, status, err)
}
