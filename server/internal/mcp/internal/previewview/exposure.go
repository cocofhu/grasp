// Package previewview projects a preview registration into its browser URL.
package previewview

import (
	"context"

	previewexposeapi "github.com/cocofhu/grasp/internal/previewexpose/api"
)

func StrategyName(exp previewexposeapi.Exposer) string {
	if exp == nil {
		return previewexposeapi.StrategyNone
	}
	return exp.Name()
}

// RecordURL exposes only registrations bound under the current strategy.
func RecordURL(ctx context.Context, exp previewexposeapi.Exposer, target previewexposeapi.Target, binding previewexposeapi.Binding) string {
	if exp == nil || string(binding.Strategy) != exp.Name() {
		return ""
	}
	return exp.URL(ctx, target, binding)
}
