// Package identity binds the tenant, account permissions, usage and audit
// to a single installation database for the lifetime of a node.
package identity

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"

	"gorm.io/gorm"

	"github.com/cocofhu/grasp/internal/config"
	accounts "github.com/cocofhu/grasp/plugins/identity/accounts"
	"github.com/cocofhu/grasp/plugins/identity/audit"
	auditapi "github.com/cocofhu/grasp/plugins/identity/audit/api"
	"github.com/cocofhu/grasp/plugins/identity/installation"
	tokenledger "github.com/cocofhu/grasp/plugins/identity/usage"
)

type Options struct{ Config func() *config.Config }
type Storage interface{ Database() *gorm.DB }
type Service struct {
	tenant       string
	Auth         accounts.AuthModule
	SSHKeys      *accounts.SSHKeys
	Audit        *audit.Service
	Usage        *tokenledger.Module
	Installation *installation.Service
	Settings     *installation.SettingsService
}

func New(ctx context.Context, cfg *config.Config, options Options, storage Storage) (*Service, error) {
	db := storage.Database()
	current := options.Config
	if current == nil {
		current = func() *config.Config { return cfg }
	}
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
	svc := &Service{
		tenant: id, Auth: auth, SSHKeys: accounts.NewSSHKeys(db, current),
		Audit: events, Usage: tokenledger.New(db), Installation: installation.New(db),
		Settings: installation.NewSettingsService(db, nil, current),
	}
	if err := svc.Usage.Start(filepath.Join(cfg.Storage.BlobsRoot, "token-ledger", id)); err != nil {
		return svc, fmt.Errorf("open token ledger: %w", err)
	}
	return svc, nil
}
func (s *Service) TenantID() string            { return s.tenant }
func (s *Service) Close(context.Context) error { s.Usage.Stop(); return nil }
