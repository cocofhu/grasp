// Package modelconfig assembles the model connection and configuration services.
package modelconfig

import (
	"github.com/cocofhu/grasp/internal/credential"
	"github.com/cocofhu/grasp/internal/modelconfig/api"
	"github.com/cocofhu/grasp/internal/modelconfig/internal/app"
	"github.com/cocofhu/grasp/internal/modelconfig/internal/store"
	"gorm.io/gorm"
)

func NewConnections(db *gorm.DB) api.Connections {
	return app.NewModelConnectionService(store.New(db), credential.New(db, DeleteConnectionsForCredential))
}

func NewConfigurations(db *gorm.DB) api.Configurations {
	return app.NewModelConfigurationService(store.New(db), NewConnections(db))
}

// DeleteConnectionsForCredential joins the current credential transaction.
// The composition root passes it to Credential until #1474 moves the full
// transaction into a unit of work.
func DeleteConnectionsForCredential(tx *gorm.DB, credentialID string) error {
	return store.DeleteConnectionsForCredential(tx, credentialID)
}
