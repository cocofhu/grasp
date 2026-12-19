package storage

import (
	"github.com/cocofhu/grasp/internal/solo/api"
	"github.com/cocofhu/grasp/internal/solo/internal/store"
	"gorm.io/gorm"
)

func NewFileDeliveryReplies(db *gorm.DB) api.FileDeliveryReplies {
	return store.NewFileDeliveryReplies(db)
}
