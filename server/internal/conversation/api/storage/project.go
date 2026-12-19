package storage

import (
	"gorm.io/gorm"

	"github.com/cocofhu/grasp/internal/conversation/api"
	"github.com/cocofhu/grasp/internal/conversation/internal/store"
)

func BindingFor(row *api.Session) api.ChatBinding { return store.BindingFor(row) }

func ProjectSessions(db *gorm.DB) api.ProjectSessions { return NewRecords(db) }
