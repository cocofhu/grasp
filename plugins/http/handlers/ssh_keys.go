package handlers

import (
	"context"

	auth "github.com/cocofhu/grasp/plugins/identity/accounts/httpapi"
)

func (h *Handlers) IsAdmin(ctx context.Context, username string) bool {
	return h.Auth != nil && h.Auth.IsAdmin(ctx, username)
}

func (h *Handlers) HasSSHKey(ctx context.Context, username string) bool {
	return h.SSHKeys != nil && h.SSHKeys.HasKey(ctx, username)
}

// SSHKeyRoutes binds the runtime key store once for the authenticated account routes.
func (h *Handlers) SSHKeyRoutes() auth.KeyHandlers {
	return auth.KeyHandlers{
		SSHKeys: h.SSHKeys, Username: h.AuthenticatedUsername,
		WriteError: writeError, InvalidRequestBody: errInvalidRequestBody,
	}
}
