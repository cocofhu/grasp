// Package agentcatalogtest assembles Agent services for integration tests.
package agentcatalogtest

import (
	"github.com/cocofhu/grasp/plugins/agent/api/grants"
	agentcatalog "github.com/cocofhu/grasp/plugins/agent/catalog"
	"github.com/cocofhu/grasp/plugins/agent/catalog/internal/app"
)

func New(root string) *agentcatalog.Service {
	return app.New(root, agentcatalog.Options{ValidateCapabilities: grants.Validate})
}

func NewShared(root string) *agentcatalog.Shared { return app.NewSharedAgentService(root) }
