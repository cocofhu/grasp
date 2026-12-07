package fixture

import (
	"github.com/cocofhu/grasp/internal/workspacechanges/internal/legacy"
	"gorm.io/gorm"
)

type Baseline legacy.WorkspaceChangeBaseline
type Tree = legacy.WorkspaceChangeTree
type Snapshot legacy.WorkspaceChangeSnapshot
type Repository = legacy.WorkspaceChangeRepository
type Path = legacy.WorkspaceChangePath
type Content legacy.WorkspaceChangeContent

func CreateBaseline(db *gorm.DB, row *Baseline) error {
	return db.Create((*legacy.WorkspaceChangeBaseline)(row)).Error
}

func CreateSnapshot(db *gorm.DB, row *Snapshot) error {
	return db.Create((*legacy.WorkspaceChangeSnapshot)(row)).Error
}

func CreateContent(db *gorm.DB, row *Content) error {
	return db.Create((*legacy.WorkspaceChangeContent)(row)).Error
}
