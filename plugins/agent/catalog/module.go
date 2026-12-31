// Package agentcatalog assembles the Agent catalog.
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
)

// Open binds the catalog to the current installation.
func Open(db *gorm.DB, options Options) (*Service, error) { return app.Open(db, options) }

var (
	_ api.Profiles     = (*Service)(nil)
	_ api.Workspace    = (*Service)(nil)
	_ api.Provisioning = (*Service)(nil)
)
