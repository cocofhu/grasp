// Package pathproxy keeps the platform proxy as the only browser address.
package pathproxy

import (
	"context"

	"github.com/cocofhu/grasp/plugins/agent-loop/preview/internal/address"
	"github.com/cocofhu/grasp/plugins/agent-loop/preview/internal/origin"
)

type exposer struct{}

var singleton address.Exposer = exposer{}

// New returns the path-only provider.
func New(_ context.Context, _ origin.Base) address.Exposer { return singleton }

func (exposer) Name() string { return address.StrategyNone }

func (exposer) Bind(_ context.Context) (address.Binding, error) {
	return address.Binding{Strategy: address.None}, nil
}

func (exposer) URL(_ context.Context, b address.Binding, target address.Target) string {
	if b.Strategy != address.None || b.Key != "" {
		return ""
	}
	return target.Mount + target.Entry
}
