package fixture

import (
	"github.com/cocofhu/grasp/internal/workspacechanges/api"
	"github.com/cocofhu/grasp/internal/workspacechanges/internal/store"
	"gorm.io/gorm"
)

type Baseline store.WorkspaceChangeBaseline
type Tree = api.Tree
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
