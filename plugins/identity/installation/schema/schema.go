package schema

import (
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// Seed supplies the initial name once, preserving later edits on restart.
func Seed(db *gorm.DB) error {
	return db.Clauses(clause.OnConflict{DoNothing: true}).Create(&Setting{
		Key:   KeySystemName,
		Value: DefaultInstallationName,
	}).Error
}
