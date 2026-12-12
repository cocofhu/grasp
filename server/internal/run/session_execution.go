package run

import (
	"gorm.io/gorm"

	"github.com/cocofhu/grasp/internal/run/internal/store"
)

func NewSessionExecution(db *gorm.DB) *store.SessionExecution {
	return store.NewSessionExecution(db)
}
