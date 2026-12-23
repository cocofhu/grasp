package storage

import (
	"context"

	"gorm.io/gorm"

	"github.com/cocofhu/grasp/internal/config"
	"github.com/cocofhu/grasp/kernel/registry"
	"github.com/cocofhu/grasp/plugins/storage/blob"
	"github.com/cocofhu/grasp/plugins/storage/objectstore"
)

type Inputs struct {
	Context context.Context
	Config  *config.Config
	Options Options
}

type Outputs struct {
	Service *Service `cap:"storage"`
	DB      *gorm.DB
	Blobs   blob.Store
	Backups objectstore.Store
}

func Register(env registry.Env, in Inputs) (Outputs, error) {
	s, err := New(in.Context, in.Config, in.Options)
	if s != nil {
		env.OnStop(s.Close)
	}
	if err != nil {
		return Outputs{}, err
	}
	return Outputs{Service: s, DB: s.DB, Blobs: s.Blobs, Backups: s.Backups}, nil
}
