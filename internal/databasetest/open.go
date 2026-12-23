package databasetest

import (
	"gorm.io/gorm"

	"github.com/cocofhu/grasp/cmd/grasp/serverschema"
	"github.com/cocofhu/grasp/plugins/storage/database"
	config "github.com/cocofhu/grasp/plugins/storage/settings"
)

var migratedSchema = database.NewSchema(serverschema.ProductID, Tables(), serverschema.SeedInstallation, serverschema.TenantID)

// OpenSQLiteTest clones the schema of the providers under test.
func OpenSQLiteTest(path string) (*gorm.DB, error) {
	return migratedSchema.OpenSQLiteTest(path)
}

// OpenSQLite opens or initializes a SQLite test installation.
func OpenSQLite(path string) (*gorm.DB, error) {
	return migratedSchema.OpenSQLite(path)
}

// OpenWithFiles opens or initializes a test installation with explicit data directories.
func OpenWithFiles(cfg config.DatabaseConfig, root string, freshDirs ...string) (*gorm.DB, error) {
	return migratedSchema.OpenWithFiles(cfg, root, freshDirs...)
}

func OpenExisting(cfg config.DatabaseConfig) (*gorm.DB, error) {
	return migratedSchema.OpenExisting(cfg)
}
