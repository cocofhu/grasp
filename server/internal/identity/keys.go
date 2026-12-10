package identity

import (
	"context"

	"github.com/cocofhu/grasp/internal/config"
	"github.com/cocofhu/grasp/internal/identity/api"
	"github.com/cocofhu/grasp/internal/identity/internal/keys"
	"gorm.io/gorm"
)

// NewWorkflowAPIKeys binds the lifecycle to the owning workflow lookup.
func NewWorkflowAPIKeys(db *gorm.DB, checkWorkflow func(context.Context, string) error) api.WorkflowAPIKeys {
	return keys.NewAPIKeyService(db, checkWorkflow)
}

// SSHKeys binds key management and gateway authorization to the same key store.
type SSHKeys struct {
	api.SSHKeys
	api.SSHKeyAuthorizer
	setRevokeHook func(func(string))
}

func NewSSHKeys(db *gorm.DB, cfg func() *config.Config) *SSHKeys {
	service := keys.NewSSHKeyService(db, cfg)
	return &SSHKeys{SSHKeys: service, SSHKeyAuthorizer: service, setRevokeHook: service.SetRevokeHook}
}

// SetRevokeHook binds the gateway's connection revocation callback.
func (s *SSHKeys) SetRevokeHook(revoke func(fingerprint string)) {
	s.setRevokeHook(revoke)
}
