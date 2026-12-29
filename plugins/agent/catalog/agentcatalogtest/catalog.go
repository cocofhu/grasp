// Package agentcatalogtest assembles Agent services for integration tests.
package agentcatalogtest

import (
	"github.com/cocofhu/grasp/plugins/agent/api/grants"
	agentcatalog "github.com/cocofhu/grasp/plugins/agent/catalog"
	"github.com/cocofhu/grasp/plugins/agent/catalog/internal/app"
)

type Options = agentcatalog.Options

func New(root string) *agentcatalog.Service {
	return NewWithOptions(root, Options{})
}

// NewWithOptions applies the same validation defaults as New.
func NewWithOptions(root string, options Options) *agentcatalog.Service {
	if options.ValidateCapabilities == nil {
		options.ValidateCapabilities = grants.Validate
	}
	return app.New(root, options)
}

func NewShared(root string) *agentcatalog.Shared { return app.NewSharedAgentService(root) }
