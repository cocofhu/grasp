// Package fixture gives Repository tests access to persisted repository data.
package fixture

import (
	"gorm.io/gorm"

	"github.com/cocofhu/grasp/internal/repositories/internal/store"
)

type Row store.Repository

func Create(db *gorm.DB, row *Row) error {
	return db.Create((*store.Repository)(row)).Error
}

func First(db *gorm.DB, row *Row) error {
	return db.First((*store.Repository)(row)).Error
}

func Delete(db *gorm.DB, id string) error {
	return db.Delete(&store.Repository{}, "id = ?", id).Error
}
