package filestore

import (
	"context"
	"errors"

	"github.com/cocofhu/grasp/plugins/storage/filestore/api"
	"github.com/cocofhu/grasp/plugins/storage/filestore/local"
)

func newRegistry() *api.Registry {
	registry := &api.Registry{}
	registry.Register(api.Local, local.New)
	return registry
}

func New(root string) (*Store, error) {
	open, ok := newRegistry().Lookup(api.Local)
	if !ok {
		return nil, errors.New("local file storage provider is not registered")
	}
	backend, err := open(context.Background(), root)
	if err != nil {
		return nil, err
	}
	return &Store{backend: backend}, nil
}
