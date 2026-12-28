// Package changes is the built-in workspace changes feature plugin.
package changes

import (
	"context"
	"errors"
	"time"

	"gorm.io/gorm"

	"github.com/cocofhu/grasp/kernel/lifecycle"
	"github.com/cocofhu/grasp/kernel/registry"
	changesapi "github.com/cocofhu/grasp/plugins/projects/workspaces/api/changes"
	"github.com/cocofhu/grasp/plugins/projects/workspaces/api/changes/capture"
	"github.com/cocofhu/grasp/plugins/workspace-changes/internal/app"
)

type Inputs struct {
	DB        *gorm.DB
	MaxBytes  int64                                             `cap:"storage.max-file-bytes"`
	LockSpace func(*gorm.DB, string) error                      `cap:"projects.lock-space"`
	Members   func(*gorm.DB, string) ([]changesapi.Repo, error) `cap:"projects.members"`
}

type Outputs struct {
	Observers *capture.Hooks
	Reader    changesapi.Reader
}

const defaultCleanupInterval = time.Minute

type Config struct {
	CleanupInterval time.Duration `yaml:"cleanup_interval"`
}

func Register(env registry.Env, in Inputs) (Outputs, error) {
	if in.DB == nil || in.LockSpace == nil || in.Members == nil {
		return Outputs{}, errors.New("workspace changes requires storage and workspace ownership")
	}
	cfg := Config{CleanupInterval: defaultCleanupInterval}
	if err := env.DecodeConfig(&cfg); err != nil {
		return Outputs{}, err
	}
	if cfg.CleanupInterval <= 0 {
		return Outputs{}, errors.New("cleanup_interval must be positive")
	}
	m := New(in.DB, in.MaxBytes, Owners{LockSpace: in.LockSpace, Members: in.Members})
	m.cleanupInterval = cfg.CleanupInterval
	env.OnStart(func(ctx context.Context) (lifecycle.Stop, error) {
		m.Start(ctx)
		return m.Close, nil
	})
	hooks := capture.Hooks{Resident: m.Resident(), Retire: app.RetireSpaces}
	return Outputs{Observers: &hooks, Reader: m.Reader()}, nil
}
