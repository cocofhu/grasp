package nodereg

import (
	"github.com/cocofhu/grasp/internal/nodereg/api"
	"github.com/cocofhu/grasp/internal/nodereg/staging/agent"
	"github.com/cocofhu/grasp/internal/nodereg/staging/branch"
	"github.com/cocofhu/grasp/internal/nodereg/staging/humangate"
	"github.com/cocofhu/grasp/internal/nodereg/staging/input"
	"github.com/cocofhu/grasp/internal/nodereg/staging/output"
	"github.com/cocofhu/grasp/internal/nodereg/staging/setvar"
)

var builtins = newRegistry()

func newRegistry() *api.Registry {
	registry := &api.Registry{}
	registry.Register(input.New())
	registry.Register(output.New())
	registry.Register(setvar.New())
	registry.Register(branch.New())
	registry.Register(agent.New())
	registry.Register(humangate.New())
	return registry
}

// Lookup returns the executor and specification registered for a graph node.
func Lookup(name api.Name) (api.Provider, bool) {
	return builtins.Lookup(name)
}
