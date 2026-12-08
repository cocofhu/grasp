// Package projecttest provides fixtures for persisted Project data.
package projecttest

import (
	"github.com/cocofhu/grasp/internal/project/internal/fixture"
	"gorm.io/gorm"
)

type Row = fixture.Row

func Create(db *gorm.DB, row *Row) error { return fixture.Create(db, row) }

func First(db *gorm.DB, row *Row) error { return fixture.First(db, row) }

func Delete(db *gorm.DB, id string) error { return fixture.Delete(db, id) }
