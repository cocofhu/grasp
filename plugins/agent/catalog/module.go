// Package agentcatalog assembles the Agent and shared workspace services.
package agentcatalog

import (
	"gorm.io/gorm"

	"github.com/cocofhu/grasp/plugins/agent/catalog/api"
	"github.com/cocofhu/grasp/plugins/agent/catalog/internal/app"
)

const AgentExportSchemaVersion = app.AgentExportSchemaVersion

type (
	Options = app.Options
	Service = app.AgentService
	Shared  = app.SharedAgentService
)

// Open binds the catalog to the current installation.
func Open(db *gorm.DB, options Options) (*Service, *Shared, error) { return app.Open(db, options) }

func New(root string, options Options) *Service {
	return app.New(root, options)
}

func NewShared(root string) *Shared {
	return app.NewSharedAgentService(root)
}

var (
	_ api.Profiles        = (*Service)(nil)
	_ api.Workspace       = (*Service)(nil)
	_ api.RuntimeProfiles = (*Service)(nil)
	_ api.Provisioning    = (*Service)(nil)
	_ api.SharedSettings  = (*Shared)(nil)
)
