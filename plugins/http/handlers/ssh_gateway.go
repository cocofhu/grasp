package handlers

import (
	"net/http"

	"github.com/gin-gonic/gin"

	auth "github.com/cocofhu/grasp/plugins/identity/accounts/httpapi"
	"github.com/cocofhu/grasp/plugins/sandbox/api/sshaccess"
)

// GetSSHGateway handles GET /api/ssh-gateway. A nil SSHGateway means disabled.
func (h *Handlers) GetSSHGateway(c *gin.Context) {
	username, ok := h.notificationUsername(c)
	if !ok {
		return
	}
	var g *sshaccess.Info
	if h.SSHGateway != nil {
		g = h.SSHGateway.Info()
	}
	if g == nil {
		c.JSON(http.StatusOK, gin.H{"enabled": false})
		return
	}
	allowed := !g.AdminsOnly || (h.Auth != nil && h.Auth.IsAdmin(c.Request.Context(), username))
	c.JSON(http.StatusOK, gin.H{
		"enabled":            true,
		"host":               g.PublicHost,
		"port":               g.PublicPort,
		"hostKeyFingerprint": g.HostKeyFingerprint,
		"adminsOnly":         g.AdminsOnly,
		"allowed":            allowed,
		"hasKey":             h.SSHKeys != nil && h.SSHKeys.HasKey(c.Request.Context(), username),
	})
}

func (h *Handlers) ListSSHKeys(c *gin.Context) {
	h.identityKeyHandlers().ListSSHKeys(c)
}

func (h *Handlers) AddSSHKey(c *gin.Context) {
	h.identityKeyHandlers().AddSSHKey(c)
}

func (h *Handlers) DeleteSSHKey(c *gin.Context) {
	h.identityKeyHandlers().DeleteSSHKey(c)
}
func (h *Handlers) identityKeyHandlers() auth.KeyHandlers {
	return auth.KeyHandlers{SSHKeys: h.SSHKeys, Username: h.notificationUsername, WriteError: writeError, WriteErrorStatus: writeErrorStatus, InvalidRequestBody: errInvalidRequestBody}
}
