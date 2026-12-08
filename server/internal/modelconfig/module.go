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
