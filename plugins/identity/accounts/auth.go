package identity

import (
	"context"

	"github.com/redis/go-redis/v9"
	"gorm.io/gorm"

	"github.com/cocofhu/grasp/plugins/identity/accounts/api"
	auth "github.com/cocofhu/grasp/plugins/identity/accounts/internal/authcore"
	config "github.com/cocofhu/grasp/plugins/identity/settings"
)

type AuthModule struct {
	Ports           api.Auth
	CheckMembership func(context.Context, string) error
}

type Option func(*auth.Service)

func WithRedis(client *redis.Client) Option {
	return func(s *auth.Service) { s.Redis = client }
}

func AuditChanges(write api.AuditChange) Option {
	return func(s *auth.Service) { s.Audit = write }
}

func NewAuth(db *gorm.DB, cfg func() *config.Config, options ...Option) AuthModule {
	s := auth.NewService(db, cfg)
	for _, apply := range options {
		apply(s)
	}
	ports := s.Ports()
	return AuthModule{Ports: ports, CheckMembership: s.CheckMembership}
}
