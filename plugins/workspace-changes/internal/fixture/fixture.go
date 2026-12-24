package fixture

import (
	"gorm.io/gorm"

	changesapi "github.com/cocofhu/grasp/plugins/projects/workspaces/api/changes"
	"github.com/cocofhu/grasp/plugins/workspace-changes/internal/store"
)

type Baseline store.WorkspaceChangeBaseline
type Tree = changesapi.Tree
type Snapshot store.WorkspaceChangeSnapshot
type Repository = store.WorkspaceChangeRepository
type Path = store.WorkspaceChangePath
type Content store.WorkspaceChangeContent

func CreateBaseline(db *gorm.DB, row *Baseline) error {
	return db.Create((*store.WorkspaceChangeBaseline)(row)).Error
}

func CreateSnapshot(db *gorm.DB, row *Snapshot) error {
	return db.Create((*store.WorkspaceChangeSnapshot)(row)).Error
}

func CreateContent(db *gorm.DB, row *Content) error {
	return db.Create((*store.WorkspaceChangeContent)(row)).Error
}
