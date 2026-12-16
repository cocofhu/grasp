package nodereg

import (
	"github.com/cocofhu/grasp/internal/nodereg/api"
	"github.com/cocofhu/grasp/internal/nodereg/provider/agent"
	"github.com/cocofhu/grasp/internal/nodereg/provider/input"
	"github.com/cocofhu/grasp/internal/nodereg/provider/output"
)

var builtins = newRegistry()

func newRegistry() *api.Registry {
	registry := &api.Registry{}
	registry.Register(input.New())
	registry.Register(output.New())
	registry.Register(agent.New())
	return registry
}

// Lookup returns the executor and specification registered for a graph node.
func Lookup(name api.Name) (api.Provider, bool) {
	return builtins.Lookup(name)
}
