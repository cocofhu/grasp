// Package serverschema combines the selected table providers and seeds.
package serverschema

import (
	identityschema "github.com/cocofhu/grasp/internal/identity/schema"
	installationschema "github.com/cocofhu/grasp/internal/installation/schema"
	"gorm.io/gorm"
)

// SeedInstallation runs the owning modules' idempotent seeds during bootstrap.
func SeedInstallation(db *gorm.DB) error {
	if err := installationschema.SeedInstallation(db); err != nil {
		return err
	}
	return identityschema.SeedInstallation(db)
}
