package redis

import (
	"context"

	"github.com/cocofhu/grasp/internal/config"
	"github.com/cocofhu/grasp/kernel/registry"
)

type Inputs struct {
	Context context.Context
	Config  *config.Config
	Tenant  Tenant `cap:"identity"`
}

// Signals exposes only lossy notifications. The service owns the connection.
type Signals interface {
	Notify(string)
	Watch(string) (<-chan struct{}, func())
}

type Outputs struct {
	Wakeups Signals `cap:"queue.wakeups"`
}

func Register(env registry.Env, in Inputs) (Outputs, error) {
	s, err := New(in.Context, in.Config, in.Tenant)
	if s != nil {
		env.OnStop(s.Close)
	}
	if err != nil {
		return Outputs{}, err
	}
	return Outputs{Wakeups: s}, nil
}
