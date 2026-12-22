// Package storage owns the database pool, payload store and attachment store.
package storage

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"

	"gorm.io/gorm"

	"github.com/cocofhu/grasp/internal/config"
	"github.com/cocofhu/grasp/plugins/storage/blob"
	"github.com/cocofhu/grasp/plugins/storage/database"
)

// Service is shared by all selected owners for the lifetime of one process.
type Service struct {
	DB    *gorm.DB
	Blobs blob.Store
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
	if !cfg.SandboxBackup.S3.Enabled() {
		dirs = append(dirs, cfg.SandboxBackup.LocalDir)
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
	blobs, err := blob.NewFromConfig(cfg)
	if err != nil {
		return nil, errors.Join(err, database.Close(db))
	}
	return &Service{DB: db, Blobs: blobs}, nil
}

func (s *Service) Database() *gorm.DB { return s.DB }

func (s *Service) Close(context.Context) error { return database.Close(s.DB) }
