// Package preview owns registration, feedback, and Live session storage.
package preview

import (
	"github.com/cocofhu/grasp/internal/preview/api"
	"github.com/cocofhu/grasp/internal/preview/internal/store"
	"gorm.io/gorm"
)

// NewSessions opens the Live state store on the application's database connection.
func NewSessions(db *gorm.DB) api.Sessions { return store.NewSessions(db) }
