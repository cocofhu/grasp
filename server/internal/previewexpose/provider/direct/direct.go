// Package direct exposes previews at their upstream address.
package direct

import (
	"context"
	"strings"

	"github.com/cocofhu/grasp/internal/previewexpose/api"
	"github.com/cocofhu/grasp/internal/previewexpose/origin"
)

type exposer struct{}

var singleton api.Exposer = exposer{}

// New returns the stateless direct exposer.
func New(_ context.Context, _ origin.Base) api.Exposer { return singleton }

func (exposer) Name() string { return api.StrategyDirect }

func (exposer) Bind(_ context.Context, _ api.Target) (api.Binding, error) {
	return api.Binding{Strategy: api.Direct}, nil
}

func (exposer) URL(_ context.Context, t api.Target, _ api.Binding) string {
	u := strings.TrimRight(strings.TrimSpace(t.Upstream), "/")
	if u == "" {
		return ""
	}
	return u + "/"
}
