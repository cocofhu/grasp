// Package identity binds the tenant, account permissions and audit
// to a single installation database for the lifetime of a node.
package identity

import (
	"context"
	"errors"
	"fmt"

	"gorm.io/gorm"

	accounts "github.com/cocofhu/grasp/plugins/identity/accounts"
	"github.com/cocofhu/grasp/plugins/identity/audit"
	auditapi "github.com/cocofhu/grasp/plugins/identity/audit/api"
	"github.com/cocofhu/grasp/plugins/identity/installation"
	config "github.com/cocofhu/grasp/plugins/identity/settings"
)

type Storage interface{ Database() *gorm.DB }
type Service struct {
	tenant       string
	Auth         accounts.AuthModule
	SSHKeys      *accounts.SSHKeys
	Audit        *audit.Service
	Installation *installation.Service
	Settings     *installation.SettingsService
}

func New(ctx context.Context, current func() *config.Config, storage Storage) (*Service, error) {
	db := storage.Database()
	events := audit.New(db)
	auth := accounts.NewAuth(db, current, accounts.AuditChanges(func(ctx context.Context, actor, action, target string) error {
		return events.Append(ctx, auditapi.Record{Actor: auditapi.ActorFromUsername(actor), Action: action, ResourceType: "account", ResourceID: target})
	}))
	id, err := auth.Ports.Installation.InstallationID(ctx)
	if err != nil {
		return nil, fmt.Errorf("load tenant identity: %w", err)
	}
	if id == "" {
		return nil, errors.New("missing tenant identity")
	}
	return &Service{
		tenant: id, Auth: auth, SSHKeys: accounts.NewSSHKeys(db, current),
		Audit: events, Installation: installation.New(db),
		Settings: installation.NewSettingsService(db, nil, current),
	}, nil
}

func (s *Service) TenantID() string { return s.tenant }
