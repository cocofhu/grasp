// Package modelconfig assembles the model connection and configuration services.
package modelconfig

import (
	"context"

	"gorm.io/gorm"

	"github.com/cocofhu/grasp/internal/modelconfig/api"
	"github.com/cocofhu/grasp/internal/modelconfig/api/catalog"
	"github.com/cocofhu/grasp/internal/modelconfig/internal/store"
)

// Module exposes model routing and configuration to the server.
type Module struct {
	Connections    api.Connections
	Configurations api.Configurations
}

func New(db *gorm.DB) *Module {
	return &Module{Connections: catalog.NewConnections(db), Configurations: catalog.NewConfigurations(db)}
}

// Start and Stop participate in the server lifecycle for request-scoped work.
func (*Module) Start() {}

func (*Module) Stop() {}

// DeleteConnectionsForCredential joins the current credential removal work unit.
func DeleteConnectionsForCredential(ctx context.Context, credentialID string) error {
	return store.DeleteConnectionsForCredential(ctx, credentialID)
}
