// Package repositorytest provides fixtures for persisted Repository data.
package repositorytest

import (
	"gorm.io/gorm"

	"github.com/cocofhu/grasp/internal/repositories/internal/fixture"
)

type Row = fixture.Row

func Create(db *gorm.DB, row *Row) error { return fixture.Create(db, row) }

func First(db *gorm.DB, row *Row) error { return fixture.First(db, row) }

func Delete(db *gorm.DB, id string) error { return fixture.Delete(db, id) }
