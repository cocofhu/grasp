package preview

import (
	"github.com/cocofhu/grasp/internal/preview/api"
	"github.com/cocofhu/grasp/internal/preview/internal/store"
	"gorm.io/gorm"
)

func NewRunDeletion(db *gorm.DB) api.RunDeletion {
	return store.NewRunDeletion(db)
}
