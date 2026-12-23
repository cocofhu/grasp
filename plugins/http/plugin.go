package httpplugin

import (
	"net/http"

	"github.com/cocofhu/grasp/internal/config"
	"github.com/cocofhu/grasp/kernel/registry"
	"github.com/cocofhu/grasp/plugins/http/handlers"
	"github.com/cocofhu/grasp/plugins/http/router"
)

type Inputs struct{ CurrentConfig func() *config.Config }

type Outputs struct {
	Router            func(*handlers.Handlers) http.Handler
	SetFrameAncestors func([]string) `cap:"http.frame-ancestors"`
}

func Register(_ registry.Env, in Inputs) (Outputs, error) {
	// Web can supply its embedding policy before the server publishes the router.
	var ancestors []string
	return Outputs{
		SetFrameAncestors: func(origins []string) { ancestors = origins },
		Router: func(h *handlers.Handlers) http.Handler {
			h.FrameAncestors = ancestors
			return router.New(h, in.CurrentConfig)
		},
	}, nil
}
