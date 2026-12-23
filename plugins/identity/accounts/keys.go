package identity

import (
	"gorm.io/gorm"

	"github.com/cocofhu/grasp/plugins/identity/accounts/api"
	"github.com/cocofhu/grasp/plugins/identity/accounts/internal/keys"
	config "github.com/cocofhu/grasp/plugins/identity/settings"
)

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
