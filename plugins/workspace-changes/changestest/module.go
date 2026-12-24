package changestest

import (
	"gorm.io/gorm"

	changes "github.com/cocofhu/grasp/plugins/workspace-changes"
)

func NewModule(db *gorm.DB, lock func(*gorm.DB, string) error) *changes.Module {
	return changes.New(db, 0, changes.Owners{LockSpace: lock})
}
