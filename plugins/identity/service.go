// Package identity binds account permissions, settings and audit.
package identity

import (
	"context"

	"github.com/redis/go-redis/v9"
	"gorm.io/gorm"

	accounts "github.com/cocofhu/grasp/plugins/identity/accounts"
	"github.com/cocofhu/grasp/plugins/identity/audit"
	auditapi "github.com/cocofhu/grasp/plugins/identity/audit/api"
	"github.com/cocofhu/grasp/plugins/identity/installation"
	config "github.com/cocofhu/grasp/plugins/identity/settings"
)

type Storage interface{ Database() *gorm.DB }
type Service struct {
	Auth         accounts.AuthModule
	SSHKeys      *accounts.SSHKeys
	Audit        *audit.Service
	Installation *installation.Service
	Settings     *installation.SettingsService
}

func New(current func() *config.Config, storage Storage, client *redis.Client) *Service {
	db := storage.Database()
	events := audit.New(db)
	auth := accounts.NewAuth(db, current, accounts.WithRedis(client), accounts.AuditChanges(func(ctx context.Context, actor, action, target string) error {
		return events.Append(ctx, auditapi.Record{Actor: auditapi.ActorFromUsername(actor), Action: action, ResourceType: "account", ResourceID: target})
	}))
	return &Service{
		Auth: auth, SSHKeys: accounts.NewSSHKeys(db),
		Audit: events, Installation: installation.New(db),
		Settings: installation.NewSettingsService(db, *current()),
	}
}
