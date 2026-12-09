package sandbox

import (
	"github.com/cocofhu/grasp/internal/sandbox/api"
	"github.com/cocofhu/grasp/internal/sandbox/internal/store"
	"gorm.io/gorm"
)

func NewRunDeletion(db *gorm.DB) api.RunDeletion {
	return store.NewRecords(db)
}
