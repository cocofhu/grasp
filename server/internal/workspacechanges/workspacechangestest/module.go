package workspacechangestest

import (
	"github.com/cocofhu/grasp/internal/folders"
	"github.com/cocofhu/grasp/internal/workspacechanges"
	"gorm.io/gorm"
)

func NewModule(db *gorm.DB) *workspacechanges.Module {
	return workspacechanges.New(db, 0, workspacechanges.Owners{LockSpace: folders.LockSpace})
}
