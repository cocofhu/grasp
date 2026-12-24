// Package catalog binds model selection and configuration to a database.
package catalog

import (
	"gorm.io/gorm"

	"github.com/cocofhu/grasp/plugins/agent/credentials/api/modelaccess"
	"github.com/cocofhu/grasp/plugins/agent/modelconfig/api"
	"github.com/cocofhu/grasp/plugins/agent/modelconfig/internal/app"
	"github.com/cocofhu/grasp/plugins/agent/modelconfig/internal/store"
)

func NewConnections(db *gorm.DB, write api.ConnectionWrite) api.Connections {
	return app.NewModelConnectionService(store.New(db), modelaccess.New(db), write)
}

func NewConfigurations(db *gorm.DB) api.Configurations {
	return app.NewModelConfigurationService(store.New(db), NewConnections(db, nil))
}

// NewSelection binds model validation to the saved catalog.
func NewSelection(db *gorm.DB) api.Selection {
	if db == nil {
		return api.Selection{}
	}
	return api.Selection{Configuration: NewConfigurations(db).Get, Connection: NewConnections(db, nil).Get}
}
