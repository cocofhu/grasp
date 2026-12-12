package databasetest

import (
	"github.com/cocofhu/grasp/internal/config"
	"github.com/cocofhu/grasp/internal/database"
	"github.com/cocofhu/grasp/internal/serverschema"
	"gorm.io/gorm"
)

var migratedSchema = database.NewSchema(serverschema.Tables(), serverschema.SeedInstallation, serverschema.Upgrade)

// OpenSQLiteTest clones the production schema for a test.
func OpenSQLiteTest(path string) (*gorm.DB, error) {
	return migratedSchema.OpenSQLiteTest(path)
}

// OpenSQLite opens or migrates a SQLite installation.
func OpenSQLite(path string) (*gorm.DB, error) {
	return migratedSchema.OpenSQLite(path)
}

// OpenWithFiles opens or migrates an installation with explicit data directories.
func OpenWithFiles(cfg config.DatabaseConfig, root string, freshDirs ...string) (*gorm.DB, error) {
	return migratedSchema.OpenWithFiles(cfg, root, freshDirs...)
}
