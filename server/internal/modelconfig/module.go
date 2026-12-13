// Package modelconfig assembles the model connection and configuration services.
package modelconfig

import (
	"context"

	"github.com/cocofhu/grasp/internal/credential"
	"github.com/cocofhu/grasp/internal/modelconfig/api"
	"github.com/cocofhu/grasp/internal/modelconfig/internal/app"
	"github.com/cocofhu/grasp/internal/modelconfig/internal/store"
	"gorm.io/gorm"
)

// Module exposes model routing and configuration to the server.
type Module struct {
	Connections    api.Connections
	Configurations api.Configurations
}

func New(db *gorm.DB) *Module {
	return &Module{Connections: NewConnections(db), Configurations: NewConfigurations(db)}
}

// Start and Stop participate in the server lifecycle for request-scoped work.
func (*Module) Start() {}

func (*Module) Stop() {}

func NewConnections(db *gorm.DB) api.Connections {
	return app.NewModelConnectionService(store.New(db), credential.New(db, nil))
}

func NewConfigurations(db *gorm.DB) api.Configurations {
	return app.NewModelConfigurationService(store.New(db), NewConnections(db))
}

// DeleteConnectionsForCredential joins the current credential removal work unit.
func DeleteConnectionsForCredential(ctx context.Context, credentialID string) error {
	return store.DeleteConnectionsForCredential(ctx, credentialID)
}

// NewSelection binds model validation to the saved catalog.
func NewSelection(db *gorm.DB) api.Selection {
	if db == nil {
		return api.Selection{}
	}
	return api.Selection{Configuration: NewConfigurations(db).Get, Connection: NewConnections(db).Get}
}
