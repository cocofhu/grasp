package api

import (
	"context"
	"slices"
)

// Name is the persisted acpBackend key selected by the runtime.
type Name string

// ACPBuilder creates an Agent execution provider with the runtime's existing
// host, configuration, and state. Adapters supply the selected backend.
type ACPBuilder[P any] func(context.Context, Name) P

type Adapter[P any] struct {
	Name  Name
	Build func(context.Context, ACPBuilder[P]) P
}

// ForACP binds a backend to the shared ACP execution provider.
func ForACP[P any](name Name) Adapter[P] {
	return Adapter[P]{
		Name: name,
		Build: func(ctx context.Context, create ACPBuilder[P]) P {
			return create(ctx, name)
		},
	}
}

type Registry[P any] struct {
	adapters []Adapter[P]
}

func (r *Registry[P]) Register(adapter Adapter[P]) {
	if adapter.Name == "" || adapter.Build == nil {
		panic("invalid Agent backend adapter: " + string(adapter.Name))
	}
	for _, existing := range r.adapters {
		if existing.Name == adapter.Name {
			panic("duplicate Agent backend adapter: " + string(adapter.Name))
		}
	}
	r.adapters = append(r.adapters, adapter)
}

func (r *Registry[P]) Entries() []Adapter[P] {
	return slices.Clone(r.adapters)
}
