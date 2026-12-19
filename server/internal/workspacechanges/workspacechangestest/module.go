package workspacechangestest

import (
	"gorm.io/gorm"

	"github.com/cocofhu/grasp/internal/projects"
	"github.com/cocofhu/grasp/internal/workspacechanges"
)

func NewModule(db *gorm.DB) *workspacechanges.Module {
	return workspacechanges.New(db, 0, workspacechanges.Owners{LockSpace: projects.LockSpace})
}
