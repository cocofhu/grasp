package storage

import (
	"context"

	"gorm.io/gorm"

	"github.com/cocofhu/grasp/kernel/registry"
	"github.com/cocofhu/grasp/plugins/storage/blob"
	"github.com/cocofhu/grasp/plugins/storage/objectstore"
	config "github.com/cocofhu/grasp/plugins/storage/settings"
)

type Inputs struct {
	Context context.Context
	Config  *config.Config
	Options Options
}

type Outputs struct {
	Ping         func(context.Context) error `cap:"storage.ping"`
	Service      *Service                    `cap:"storage"`
	DB           *gorm.DB
	UsageBucket  objectstore.Bucket `cap:"storage.usage"`
	MaxFileBytes int64              `cap:"storage.max-file-bytes"`
	Blobs        blob.Store
	Backups      objectstore.Store
	Bootstrap    objectstore.ImmutableBucket
}

func Register(env registry.Env, in Inputs) (Outputs, error) {
	s, err := New(in.Context, in.Config, in.Options)
	if s != nil {
		env.OnStop(s.Close)
	}
	if err != nil {
		return Outputs{}, err
	}
	return Outputs{Ping: s.Ping, Service: s, DB: s.DB, UsageBucket: s.Usage, MaxFileBytes: in.Config.Storage.MaxFileBytes, Blobs: s.Blobs, Backups: s.Backups, Bootstrap: s.Bootstrap}, nil
}
