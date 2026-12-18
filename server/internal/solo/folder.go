package solo

import (
	"gorm.io/gorm"

	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/solo/api"
	"github.com/cocofhu/grasp/internal/solo/internal/store"
)

func BindingFor(row *models.SoloSession) api.ChatBinding { return store.BindingFor(row) }

func FolderSessions(db *gorm.DB) api.FolderSessions { return NewRecords(db) }
