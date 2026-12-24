package storage

import (
	"gorm.io/gorm"

	"github.com/cocofhu/grasp/plugins/conversation/records/api"
	"github.com/cocofhu/grasp/plugins/conversation/records/internal/store"
)

// ReferenceIndex is constructed only by the optional conversation source.
// Its candidate and anchor queries stay out of the general Records interface.
func ReferenceIndex(db *gorm.DB) api.ReferenceIndex {
	return store.NewReferenceIndex(store.NewRecords(db))
}
