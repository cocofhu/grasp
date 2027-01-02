package databasetest

import (
	"crypto/sha256"
	"fmt"
	"os"

	"gorm.io/gorm"

	"github.com/cocofhu/grasp/cmd/grasp/serverschema"
	"github.com/cocofhu/grasp/plugins/storage/database"
	"github.com/cocofhu/grasp/plugins/storage/filestore"
	"github.com/cocofhu/grasp/plugins/storage/objectstore"
	config "github.com/cocofhu/grasp/plugins/storage/settings"
)

var migratedSchema = database.NewSchema(Tables(), serverschema.Seed)

// OpenSchema initializes all tables without attaching a file store.
func OpenSchema(cfg config.DatabaseConfig) (*gorm.DB, error) {
	return migratedSchema.Open(cfg)
}

// OpenWithFiles opens or initializes a test installation using the integration bucket or an isolated test directory.
func OpenWithFiles(cfg config.DatabaseConfig, root string) (*gorm.DB, error) {
	db, err := migratedSchema.Open(cfg)
	if endpoint := os.Getenv("GRASP_TEST_S3"); err == nil && endpoint != "" {
		// Peers of one test database share a prefix, even across processes.
		scope := sha256.Sum256([]byte(cfg.DSN))
		s3 := S3Config(endpoint)
		s3.Prefix = fmt.Sprintf("%x/payloads", scope)
		bucket, openErr := objectstore.NewS3(s3, 0)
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
