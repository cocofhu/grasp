package changestest

import (
	"gorm.io/gorm"

	"github.com/cocofhu/grasp/internal/changes"
	"github.com/cocofhu/grasp/internal/projects"
)

func NewModule(db *gorm.DB) *changes.Module {
	return changes.New(db, 0, changes.Owners{LockSpace: projects.LockSpace})
}
