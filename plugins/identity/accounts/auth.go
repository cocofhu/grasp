package identity

import (
	"github.com/cocofhu/grasp/internal/config"
	"github.com/cocofhu/grasp/plugins/identity/accounts/api"
	auth "github.com/cocofhu/grasp/plugins/identity/accounts/internal/authcore"
	"gorm.io/gorm"
)

type AuthModule struct {
	Ports api.Auth
}

func NewAuth(db *gorm.DB, cfg func() *config.Config) AuthModule {
	ports := auth.NewService(db, cfg).Ports()
	return AuthModule{Ports: ports}
}
