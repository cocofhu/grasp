package artifact

import (
	"github.com/cocofhu/grasp/internal/artifact/api"
	"github.com/cocofhu/grasp/internal/artifact/internal/store"
	"gorm.io/gorm"
)

func NewRunDeletion(db *gorm.DB) api.RunDeletion {
	return store.NewRunDeletion(db)
}
