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

// RecordURL retains an existing URL until a registration using a different
// strategy is bound again. A legacy registration can be read from its host.
func RecordURL(ctx context.Context, exp api.Exposer, target api.Target, binding api.Binding, current string) string {
	if binding.Strategy != api.Unset && string(binding.Strategy) != StrategyName(exp) {
		return current
	}
	if exp == nil {
		return ""
	}
	return exp.URL(ctx, target, binding)
}
