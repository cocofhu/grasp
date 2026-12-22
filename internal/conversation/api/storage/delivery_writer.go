package storage

import (
	"gorm.io/gorm"

	"github.com/cocofhu/grasp/internal/conversation/api"
	"github.com/cocofhu/grasp/internal/conversation/internal/store"
)

func NewFileDeliveryReplies(db *gorm.DB) api.FileDeliveryReplies {
	return store.NewFileDeliveryReplies(db)
}
