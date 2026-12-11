package run

import (
	"github.com/cocofhu/grasp/internal/run/internal/store"
	"gorm.io/gorm"
)

func NewSessionExecution(db *gorm.DB) *store.SessionExecution {
	return store.NewSessionExecution(db)
}
