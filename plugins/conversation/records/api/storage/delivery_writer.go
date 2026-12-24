package storage

import (
	"gorm.io/gorm"

	"github.com/cocofhu/grasp/plugins/conversation/records/api"
	"github.com/cocofhu/grasp/plugins/conversation/records/internal/store"
)

func NewFileDeliveryReplies(db *gorm.DB) api.FileDeliveryReplies {
	return store.NewFileDeliveryReplies(db)
}
