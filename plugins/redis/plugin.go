package redis

import (
	"context"
	"os"

	"github.com/cocofhu/grasp/kernel/registry"
)

type Inputs struct {
	Context context.Context
	Tenant  Tenant `cap:"identity"`
}

// Signals exposes only lossy notifications. The service owns the connection.
type Signals interface {
	Notify(string)
	NotifyPeers(string)
	Watch(string) (<-chan struct{}, func())
}

type Outputs struct {
	Wakeups Signals `cap:"queue.wakeups"`
	Deltas  Deltas  `cap:"queue.deltas"`
}

func Register(env registry.Env, in Inputs) (Outputs, error) {
	s, err := New(in.Context, os.Getenv("GRASP_REDIS_URL"), in.Tenant)
	if s != nil {
		env.OnStop(s.Close)
	}
	if err != nil {
		return Outputs{}, err
	}
	return Outputs{Wakeups: s, Deltas: s}, nil
}
