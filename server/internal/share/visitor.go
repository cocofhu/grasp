package share

import (
	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/share/api"
	"github.com/cocofhu/grasp/internal/share/internal/store"
	"gorm.io/gorm"
)

// VisitorsFor binds visitor conversation storage to the supplied database.
func VisitorsFor(db *gorm.DB) api.Visitors[models.ReactMessage] {
	return store.NewVisitors(db)
}
