package storage

import (
	"gorm.io/gorm"

	"github.com/cocofhu/grasp/internal/solo/api"
	"github.com/cocofhu/grasp/internal/solo/internal/store"
)

func BindingFor(row *api.Session) api.ChatBinding { return store.BindingFor(row) }

func ProjectSessions(db *gorm.DB) api.ProjectSessions { return NewRecords(db) }
