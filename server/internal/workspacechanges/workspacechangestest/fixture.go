package workspacechangestest

import (
	"github.com/cocofhu/grasp/internal/workspacechanges/internal/fixture"
	"gorm.io/gorm"
)

type Baseline = fixture.Baseline
type Tree = fixture.Tree
type Snapshot = fixture.Snapshot
type Repository = fixture.Repository
type Path = fixture.Path
type Content = fixture.Content

func CreateBaseline(db *gorm.DB, row *Baseline) error { return fixture.CreateBaseline(db, row) }
func CreateSnapshot(db *gorm.DB, row *Snapshot) error { return fixture.CreateSnapshot(db, row) }
func CreateContent(db *gorm.DB, row *Content) error   { return fixture.CreateContent(db, row) }
