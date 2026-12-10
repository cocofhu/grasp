package previewexpose

import (
	"context"

	"github.com/cocofhu/grasp/internal/previewexpose/api"
	"github.com/cocofhu/grasp/internal/previewexpose/origin"
	"github.com/cocofhu/grasp/internal/previewexpose/provider/direct"
	"github.com/cocofhu/grasp/internal/previewexpose/provider/none"
	"github.com/cocofhu/grasp/internal/previewexpose/provider/subdomain"
)

func newRegistry() *api.Registry {
	registry := &api.Registry{}
	registry.Register(api.Direct, direct.New)
	registry.Register(api.Subdomain, subdomain.New)
	registry.Register(api.None, none.New)
	return registry
}

func registeredExposer(ctx context.Context, registry *api.Registry, name api.Name, base origin.Base) api.Exposer {
	provider, ok := registry.Lookup(name)
	if !ok {
		panic("preview exposure provider is not registered: " + string(name))
	}
	return provider(ctx, base)
}

func noneExposer(ctx context.Context) api.Exposer {
	return none.New(ctx, origin.Base{})
}
