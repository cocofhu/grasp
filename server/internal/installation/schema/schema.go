// Package schema owns the installation profile seed.
package schema

import (
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// SeedInstallation creates the singleton without overwriting an existing profile
// when startup resumes after an interrupted installation.
func SeedInstallation(db *gorm.DB) error {
	return db.Clauses(clause.OnConflict{DoNothing: true}).Create(&InstallationProfile{
		ID:   InstallationID,
		Name: DefaultInstallationName,
	}).Error
}
