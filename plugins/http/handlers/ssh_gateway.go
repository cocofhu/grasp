package handlers

import (
	"net/http"

	"github.com/gin-gonic/gin"

	auth "github.com/cocofhu/grasp/plugins/identity/accounts/httpapi"
)

// SSHGatewayInfo is the connection data users need for the SSH gateway.
type SSHGatewayInfo struct {
	PublicHost         string
	PublicPort         int
	HostKeyFingerprint string
	AdminsOnly         bool
}

// GetSSHGateway handles GET /api/ssh-gateway. A nil SSHGateway means disabled.
func (h *Handlers) GetSSHGateway(c *gin.Context) {
	username, ok := h.notificationUsername(c)
	if !ok {
		return
	}
	g := h.SSHGateway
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
