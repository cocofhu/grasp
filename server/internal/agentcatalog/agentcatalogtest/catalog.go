// Package agentcatalogtest assembles Agent services for integration tests.
package agentcatalogtest

import (
	"github.com/cocofhu/grasp/internal/agentcapabilities"
	"github.com/cocofhu/grasp/internal/agentcatalog"
)

func New(root string) *agentcatalog.Service {
	return agentcatalog.New(root, agentcatalog.Options{ValidateCapabilities: agentcapabilities.Validate})
}

func NewShared(root string) *agentcatalog.Shared { return agentcatalog.NewShared(root, nil) }
