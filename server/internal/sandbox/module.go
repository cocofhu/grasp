package sandbox

import (
	"github.com/cocofhu/grasp/internal/sandbox/internal/store"
	"gorm.io/gorm"
)

// Records supplies the persisted sandbox and archive operations.
type Records = store.Records

func NewRecords(db *gorm.DB) *Records { return store.NewRecords(db) }
