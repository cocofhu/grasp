package mcp

import (
	"context"

	"github.com/cocofhu/grasp/kernel/lifecycle"
	"github.com/cocofhu/grasp/kernel/registry"
	host "github.com/cocofhu/grasp/plugins/mcp/host"
)

type Inputs struct{}

type Outputs struct {
	Host *host.Host
}

func Register(env registry.Env, _ Inputs) (Outputs, error) {
	h := host.NewHost(nil)
	env.OnStart(func(context.Context) (lifecycle.Stop, error) {
		h.Start()
		return func(context.Context) error {
			h.Stop()
			return nil
		}, nil
	})
	return Outputs{Host: h}, nil
}
