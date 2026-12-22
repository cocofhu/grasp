package installationtest

import (
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	installationschema "github.com/cocofhu/grasp/plugins/identity/installation/schema"
)

// SeedProfile initializes a fixture database, or changes its existing installation profile.
func SeedProfile(db *gorm.DB, name, description string) error {
	now := time.Now()
	row := installationschema.InstallationProfile{
		ID:          installationschema.InstallationID,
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
