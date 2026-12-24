// Package modelconfig assembles the model connection and configuration services.
package modelconfig

import (
	"context"

	"gorm.io/gorm"

	"github.com/cocofhu/grasp/plugins/agent/modelconfig/api"
	"github.com/cocofhu/grasp/plugins/agent/modelconfig/api/catalog"
	"github.com/cocofhu/grasp/plugins/agent/modelconfig/internal/store"
)

// Module exposes model routing and configuration to the server.
type Module struct {
	Connections    api.Connections
	Configurations api.Configurations
}

func New(db *gorm.DB, write api.ConnectionWrite) *Module {
	return &Module{Connections: catalog.NewConnections(db, write), Configurations: catalog.NewConfigurations(db)}
}

// DeleteConnectionsForCredential joins the current credential removal work unit.
func DeleteConnectionsForCredential(ctx context.Context, credentialID string) error {
	return store.DeleteConnectionsForCredential(ctx, credentialID)
}
