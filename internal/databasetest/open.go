package databasetest

import (
	"os"
	"path/filepath"

	"gorm.io/gorm"

	"github.com/cocofhu/grasp/cmd/grasp/serverschema"
	"github.com/cocofhu/grasp/plugins/storage/database"
	"github.com/cocofhu/grasp/plugins/storage/filestore"
	"github.com/cocofhu/grasp/plugins/storage/objectstore"
	config "github.com/cocofhu/grasp/plugins/storage/settings"
)

var migratedSchema = database.NewSchema(serverschema.ProductID, Tables(), serverschema.SeedInstallation, serverschema.TenantID)

// OpenSQLiteTest clones the schema of the providers under test.
func OpenSQLiteTest(path string) (*gorm.DB, error) {
	db, err := migratedSchema.OpenSQLiteTest(path)
	return attach(db, err, filepath.Join(filepath.Dir(path), "payloads"))
}

// OpenSQLite opens or initializes a SQLite test installation.
func OpenSQLite(path string) (*gorm.DB, error) {
	db, err := migratedSchema.OpenSQLite(path)
	return attach(db, err, filepath.Join(filepath.Dir(path), "payloads"))
}

// OpenWithFiles opens or initializes a test installation using the integration bucket or an isolated test directory.
func OpenWithFiles(cfg config.DatabaseConfig, root string) (*gorm.DB, error) {
	db, err := migratedSchema.Open(cfg)
	if endpoint := os.Getenv("GRASP_TEST_S3"); err == nil && endpoint != "" {
		cfg := S3Config(endpoint)
		cfg.Prefix = database.TenantID(db) + "/payloads"
		bucket, openErr := objectstore.NewS3(cfg, 0)
		if openErr == nil {
			openErr = filestore.Attach(db, bucket)
		}
		if openErr != nil {
			_ = database.Close(db)
			return nil, openErr
		}
		return db, nil
	}
	return attach(db, err, root)
}

func attach(db *gorm.DB, err error, root string) (*gorm.DB, error) {
	if err != nil {
		return nil, err
	}
	if err := filestore.Attach(db, Bucket(root)); err != nil {
		_ = database.Close(db)
		return nil, err
	}
	return db, nil
}

func OpenExisting(cfg config.DatabaseConfig) (*gorm.DB, error) {
	return migratedSchema.OpenExisting(cfg)
}
