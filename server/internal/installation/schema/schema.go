// Package schema owns the installation installation seed.
package schema

import (
	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/cocofhu/grasp/internal/models"
)

// SeedInstallation creates the singleton without overwriting an existing profile
// when startup resumes after an interrupted installation.
func SeedInstallation(db *gorm.DB) error {
	return db.Clauses(clause.OnConflict{DoNothing: true}).Create(&models.InstallationProfile{
		ID:   models.InstallationID,
		Name: models.DefaultInstallationName,
	}).Error
}
