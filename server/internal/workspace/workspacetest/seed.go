package workspacetest

import (
	"time"

	"github.com/cocofhu/grasp/internal/models"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// SeedProfile initializes a fixture database, or changes its existing workspace profile.
func SeedProfile(db *gorm.DB, name, description string) error {
	now := time.Now()
	row := models.Workspace{
		ID:          models.WorkspaceID,
		Name:        name,
		Description: description,
		CreatedAt:   now,
		UpdatedAt:   now,
	}
	return db.Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "id"}},
		DoUpdates: clause.AssignmentColumns([]string{"name", "description", "updated_at"}),
	}).Create(&row).Error
}
