// Package storage owns the database pool, payload store and attachment store.
package storage

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"path/filepath"

	"gorm.io/gorm"

	"github.com/cocofhu/grasp/plugins/storage/blob"
	"github.com/cocofhu/grasp/plugins/storage/database"
	"github.com/cocofhu/grasp/plugins/storage/objectstore"
	config "github.com/cocofhu/grasp/plugins/storage/settings"
)

// Service is shared by all selected owners for the lifetime of one process.
type Service struct {
	DB          *gorm.DB
	Blobs       blob.Store
	Backups     objectstore.Store
	stopCleanup func()
}

// Options contains the schema assembled from the selected business plugins.
// FreshDirs are checked only for new installations.
type Options struct {
	Schema    *database.Schema
	FreshDirs []string
}

func New(ctx context.Context, cfg *config.Config, options Options) (*Service, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if cfg == nil || options.Schema == nil {
		return nil, errors.New("storage requires configuration and a schema")
	}
	dirs := append([]string{cfg.Storage.BlobsRoot}, options.FreshDirs...)
	local := cfg.SandboxBackup.LocalDir
	if local == "" {
		local = filepath.Join(cfg.Storage.BlobsRoot, "backups")
	}
	if !cfg.Storage.S3.Enabled() {
		dirs = append(dirs, local)
	}
	// Validate existing mounts before opening any file store on a joining node.
	if cfg.Database.TenantID != "" {
		for _, dir := range dirs {
			if err := bindDirectory(dir, cfg.Database.TenantID, true); err != nil {
				return nil, fmt.Errorf("validate tenant volume: %w", err)
			}
		}
	}
	db, err := options.Schema.OpenWithFiles(cfg.Database, filepath.Join(cfg.Storage.BlobsRoot, "payloads"), dirs...)
	if err != nil {
		return nil, fmt.Errorf("open storage: %w", err)
	}
	for _, dir := range dirs {
		if err := bindDirectory(dir, database.TenantID(db), cfg.Database.TenantID != ""); err != nil {
			return nil, errors.Join(fmt.Errorf("bind tenant storage: %w", err), database.Close(db))
		}
	}
	blobs, backups, err := objects(cfg, local, database.TenantID(db))
	if err != nil {
		return nil, errors.Join(err, database.Close(db))
	}
	service := &Service{DB: db, Blobs: blobs, Backups: backups}
	if s3 := cfg.Storage.S3; s3.Enabled() {
		// Changing buckets must never replay one store's deletes on another.
		namespace := sha256.Sum256([]byte(s3.Endpoint + "\x00" + s3.Region + "\x00" + s3.Bucket + "\x00" + s3.Prefix))
		dir := filepath.Join(cfg.Storage.BlobsRoot, "attachment-cleanup", database.TenantID(db), fmt.Sprintf("%x", namespace))
		service.stopCleanup = blobs.StartCleanup(dir)
	}
	return service, nil
}

func (s *Service) Database() *gorm.DB { return s.DB }

func (s *Service) Close(context.Context) error {
	if s.stopCleanup != nil {
		s.stopCleanup()
	}
	return database.Close(s.DB)
}

func objects(cfg *config.Config, local, tenant string) (*blob.Objects, objectstore.Store, error) {
	if !cfg.Storage.S3.Enabled() {
		files, err := blob.NewLocalFS(filepath.Join(cfg.Storage.BlobsRoot, "attachments", tenant))
		if err != nil {
			return nil, nil, err
		}
		backups, err := objectstore.NewLocal(filepath.Join(local, tenant), cfg.SandboxBackup.MaxBytes)
		return files, backups, err
	}
	bucket, err := objectstore.NewS3(cfg.Storage.S3, 0)
	if err != nil {
		return nil, nil, err
	}
	files, err := bucket.Scope(tenant+"/attachments", 0)
	if err != nil {
		return nil, nil, err
	}
	backups, err := bucket.Scope(tenant+"/backups", cfg.SandboxBackup.MaxBytes)
	return blob.New(files), backups, err
}

// Ping checks the same pool that serves the installation.
func (s *Service) Ping(ctx context.Context) error {
	pool, err := s.DB.DB()
	if err != nil {
		return err
	}
	return pool.PingContext(ctx)
}
