// Package previewview projects a preview registration into its browser URL.
package previewview

import (
	"context"

	"github.com/cocofhu/grasp/internal/previewexpose/api"
)

func StrategyName(exp api.Exposer) string {
	if exp == nil {
		return api.StrategyNone
	}
	return exp.Name()
}

// RecordURL exposes only registrations bound under the current strategy.
func RecordURL(ctx context.Context, exp api.Exposer, target api.Target, binding api.Binding) string {
	if exp == nil || string(binding.Strategy) != exp.Name() {
		return ""
	}
	return exp.URL(ctx, target, binding)
}
