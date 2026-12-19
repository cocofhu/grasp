// Package schema owns the workspace installation seed.
package schema

import (
	"github.com/cocofhu/grasp/internal/models"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// SeedInstallation creates the singleton without overwriting an existing profile
// when startup resumes after an interrupted installation.
func SeedInstallation(db *gorm.DB) error {
	return db.Clauses(clause.OnConflict{DoNothing: true}).Create(&models.Workspace{
		ID:   models.WorkspaceID,
		Name: models.DefaultWorkspaceName,
	}).Error
}
