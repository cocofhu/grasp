package identity

import (
	"gorm.io/gorm"

	"github.com/cocofhu/grasp/plugins/identity/accounts/api"
	"github.com/cocofhu/grasp/plugins/identity/accounts/internal/keys"
)

type SSHKeys struct {
	api.SSHKeys
	api.SSHKeyAuthorizer
	setRevokeHook func(func(string))
}

func NewSSHKeys(db *gorm.DB) *SSHKeys {
	service := keys.NewSSHKeyService(db)
	return &SSHKeys{SSHKeys: service, SSHKeyAuthorizer: service, setRevokeHook: service.SetRevokeHook}
}

// SetRevokeHook binds the gateway's connection revocation callback.
func (s *SSHKeys) SetRevokeHook(revoke func(fingerprint string)) {
	s.setRevokeHook(revoke)
}
