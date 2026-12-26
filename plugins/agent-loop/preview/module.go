package preview

import (
	"context"

	"github.com/cocofhu/grasp/plugins/agent-loop/preview/internal/address"
	"github.com/cocofhu/grasp/plugins/agent-loop/preview/internal/origin"
	"github.com/cocofhu/grasp/plugins/agent-loop/preview/internal/pathproxy"
	"github.com/cocofhu/grasp/plugins/agent-loop/preview/internal/subdomain"
)

func newRegistry() *address.Registry {
	registry := &address.Registry{}
	registry.Register(address.Subdomain, subdomain.New)
	registry.Register(address.None, pathproxy.New)
	return registry
}

func registeredExposer(ctx context.Context, registry *address.Registry, name address.Name, base origin.Base) address.Exposer {
	provider, ok := registry.Lookup(name)
	if !ok {
		panic("preview exposure provider is not registered: " + string(name))
	}
	return provider(ctx, base)
}

func pathProvider() address.Exposer {
	return pathproxy.New(context.Background(), origin.Base{})
}
