package filestore

import (
	"context"
	"errors"
	"path/filepath"
	"time"

	"github.com/cocofhu/grasp/internal/config"
	"github.com/cocofhu/grasp/internal/filestore/api"
	"github.com/cocofhu/grasp/internal/filestore/local"
	"github.com/cocofhu/grasp/internal/filestore/s3"
	"github.com/cocofhu/grasp/internal/s3store"
)

func newRegistry(cfg config.StorageS3Config) *api.Registry {
	registry := &api.Registry{}
	registry.Register(api.Local, local.New)
	registry.Register(api.S3, func(ctx context.Context, _ string) (api.Backend, error) {
		return s3.New(ctx, cfg)
	})
	return registry
}

func New(root string) (*Store, error) {
	return openBackend(api.Local, root, config.StorageS3Config{})
}

func NewFromConfig(cfg config.StorageConfig) (*Store, error) {
	if cfg.Driver == config.StorageS3 {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		client, err := s3store.New(cfg.S3)
		if err != nil {
			return nil, err
		}
		if err := client.StorageReady(ctx); err != nil {
			return nil, err
		}
		return openBackend(api.S3, "", cfg.S3)
	}
	return New(filepath.Join(cfg.BlobsRoot, "payloads"))
}

func openBackend(name api.Name, root string, cfg config.StorageS3Config) (*Store, error) {
	open, ok := newRegistry(cfg).Lookup(name)
	if !ok {
		return nil, errors.New("file storage provider is not registered")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	backend, err := open(ctx, root)
	if err != nil {
		return nil, err
	}
	return &Store{backend: backend}, nil
}
