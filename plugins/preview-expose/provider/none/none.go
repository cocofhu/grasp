// Package none provides VNC-only previews without a standalone URL.
package none

import (
	"context"

	"github.com/cocofhu/grasp/plugins/preview-expose/api"
	"github.com/cocofhu/grasp/plugins/preview-expose/origin"
)

type exposer struct{}

var singleton api.Exposer = exposer{}

// New returns the stateless no-exposure provider.
func New(_ context.Context, _ origin.Base) api.Exposer { return singleton }

func (exposer) Name() string { return api.StrategyNone }

func (exposer) Bind(_ context.Context) (api.Binding, error) {
	return api.Binding{Strategy: api.None}, nil
}

func (exposer) URL(_ context.Context, _ api.Binding) string { return "" }
