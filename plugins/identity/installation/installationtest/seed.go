package installationtest

import (
	"gorm.io/gorm"

	"github.com/cocofhu/grasp/plugins/identity/installation"
	"github.com/cocofhu/grasp/plugins/identity/installation/api"
)

// SeedProfile customizes the system name and description in a fixture database.
func SeedProfile(db *gorm.DB, name, description string) error {
	_, err := installation.New(db).Update(api.InstallationPatch{Name: &name, Description: &description})
	return err
}
