// Package agentcatalogtest assembles Agent services for integration tests.
package agentcatalogtest

import (
	"github.com/cocofhu/grasp/internal/agentcatalog"
	"github.com/cocofhu/grasp/internal/nodereg"
)

func New(root string) *agentcatalog.Service {
	return agentcatalog.New(root, agentcatalog.Options{ValidateCapabilities: nodereg.ValidateCapabilities})
}

func NewShared(root string) *agentcatalog.Shared { return agentcatalog.NewShared(root, nil) }
