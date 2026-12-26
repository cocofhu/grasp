package handlers

import (
	"context"

	"github.com/gin-gonic/gin"

	auth "github.com/cocofhu/grasp/plugins/identity/accounts/httpapi"
)

func (h *Handlers) IsAdmin(ctx context.Context, username string) bool {
	return h.Auth != nil && h.Auth.IsAdmin(ctx, username)
}

func (h *Handlers) HasSSHKey(ctx context.Context, username string) bool {
	return h.SSHKeys != nil && h.SSHKeys.HasKey(ctx, username)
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
	return auth.KeyHandlers{SSHKeys: h.SSHKeys, Username: h.AuthenticatedUsername, WriteError: writeError, WriteErrorStatus: writeErrorStatus, InvalidRequestBody: errInvalidRequestBody}
}
