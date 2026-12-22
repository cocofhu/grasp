// Package queries binds artifact read contracts to a session database.
package queries

import (
	"gorm.io/gorm"

	"github.com/cocofhu/grasp/internal/artifact/api"
	"github.com/cocofhu/grasp/internal/artifact/internal/app"
)

func ConversationReads(db *gorm.DB) api.ConversationReads { return app.NewReads(db) }
