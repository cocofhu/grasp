package identity

import (
	"gorm.io/gorm"

	"github.com/cocofhu/grasp/internal/config"
	"github.com/cocofhu/grasp/plugins/identity/accounts/api"
	auth "github.com/cocofhu/grasp/plugins/identity/accounts/internal/authcore"
)

type AuthModule struct {
	Ports api.Auth
}

type Option func(*auth.Service)

func AuditChanges(write api.AuditChange) Option {
	return func(s *auth.Service) { s.Audit = write }
}

func NewAuth(db *gorm.DB, cfg func() *config.Config, options ...Option) AuthModule {
	s := auth.NewService(db, cfg)
	for _, apply := range options {
		apply(s)
	}
	ports := s.Ports()
	return AuthModule{Ports: ports}
}
