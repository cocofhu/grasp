// Package storage owns the database pool, payload store and attachment store.
package storage

import (
	"context"
	"errors"
	"fmt"

	"gorm.io/gorm"

	"github.com/cocofhu/grasp/plugins/storage/blob"
	"github.com/cocofhu/grasp/plugins/storage/database"
	"github.com/cocofhu/grasp/plugins/storage/filestore"
	"github.com/cocofhu/grasp/plugins/storage/objectstore"
	config "github.com/cocofhu/grasp/plugins/storage/settings"
)

// Service is shared by all selected owners for the lifetime of one process.
type Service struct {
	DB          *gorm.DB
	Blobs       blob.Store
	Backups     objectstore.Store
	Bootstrap   objectstore.ImmutableBucket
	Usage       objectstore.Bucket
	stopCleanup func()
}

// Options contains the schema assembled from the selected business plugins.
type Options struct{ Schema *database.Schema }

func New(ctx context.Context, cfg *config.Config, options Options) (*Service, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if cfg == nil || options.Schema == nil {
		return nil, errors.New("storage requires configuration and a schema")
	}
	if err := cfg.Storage.S3.Validate(); err != nil {
		return nil, err
	}
	bucket, err := objectstore.NewS3(cfg.Storage.S3, 0)
	if err != nil {
		return nil, err
	}
	db, err := options.Schema.OpenWithNamespace(cfg.Database, func(id string, existing bool) error {
		return bindNamespace(ctx, bucket, id, existing)
	})
	if err != nil {
		return nil, fmt.Errorf("open storage: %w", err)
	}
	service, err := openObjects(db, bucket, cfg.SandboxBackup.MaxBytes)
	if err != nil {
		return nil, errors.Join(err, database.Close(db))
	}
	return service, nil
}

func openObjects(db *gorm.DB, bucket *objectstore.S3, maxBytes int64) (*Service, error) {
	prefix := database.TenantID(db) + "/"
	payloads, err := bucket.Scope(prefix+"payloads", 0)
	if err != nil {
		return nil, err
	}
	if err := filestore.Attach(db, payloads); err != nil {
		return nil, err
	}
	files, err := bucket.Scope(prefix+"attachments", 0)
	if err != nil {
		return nil, err
	}
	usage, err := bucket.Scope(prefix+"usage", 0)
	if err != nil {
		return nil, err
	}
	backups, err := bucket.Scope(prefix+"backups", maxBytes)
	if err != nil {
		return nil, err
	}
	bootstrap, err := bucket.Scope(prefix+"bootstrap", 0)
	if err != nil {
		return nil, err
	}
	blobs := blob.New(files)
	return &Service{DB: db, Blobs: blobs, Usage: usage, Backups: backups, Bootstrap: bootstrap, stopCleanup: blobs.StartCleanup(files)}, nil
}

func (s *Service) Database() *gorm.DB { return s.DB }

func (s *Service) Close(context.Context) error {
	if s.stopCleanup != nil {
		s.stopCleanup()
	}
	return database.Close(s.DB)
}

// Ping checks the same pool that serves the installation.
func (s *Service) Ping(ctx context.Context) error {
	pool, err := s.DB.DB()
	if err != nil {
		return err
	}
	return pool.PingContext(ctx)
}
