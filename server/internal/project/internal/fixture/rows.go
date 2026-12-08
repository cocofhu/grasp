// Package fixture gives Project tests access to persisted repository data.
package fixture

import (
	"github.com/cocofhu/grasp/internal/project/internal/store"
	"gorm.io/gorm"
)

type Row store.Project

func Create(db *gorm.DB, row *Row) error {
	return db.Create((*store.Project)(row)).Error
}

func First(db *gorm.DB, row *Row) error {
	return db.First((*store.Project)(row)).Error
}

func Delete(db *gorm.DB, id string) error {
	return db.Delete(&store.Project{}, "id = ?", id).Error
}
