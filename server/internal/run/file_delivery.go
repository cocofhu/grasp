package run

import (
	"github.com/cocofhu/grasp/internal/run/api"
	"github.com/cocofhu/grasp/internal/run/internal/store"
	"gorm.io/gorm"
)

func NewFileDeliveryFlags(db *gorm.DB) api.FileDeliveryFlags {
	return store.NewFileDeliveryFlags(db)
}
