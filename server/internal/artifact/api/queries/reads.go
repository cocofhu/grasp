// Package queries binds artifact read contracts to a session database.
package queries

import (
	"gorm.io/gorm"

	"github.com/cocofhu/grasp/internal/artifact/api"
	"github.com/cocofhu/grasp/internal/artifact/internal/app"
)

func SoloReads(db *gorm.DB) api.SoloReads { return app.NewReads(db) }
