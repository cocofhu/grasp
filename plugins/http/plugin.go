package httpplugin

import (
	"errors"
	"net/http"

	"github.com/cocofhu/grasp/internal/config"
	"github.com/cocofhu/grasp/kernel/registry"
	"github.com/cocofhu/grasp/plugins/http/handlers"
	"github.com/cocofhu/grasp/plugins/http/mount"
	"github.com/cocofhu/grasp/plugins/http/router"
)

type Inputs struct{ CurrentConfig func() *config.Config }

type Outputs struct {
	InstallPageHarness func(mount.PageHarness) error `cap:"http.page-harness"`
	Router             func(*handlers.Handlers) http.Handler
	SetFrameAncestors  func([]string) `cap:"http.frame-ancestors"`
}

func Register(_ registry.Env, in Inputs) (Outputs, error) {
	// Web can supply its embedding policy before the server publishes the router.
	var ancestors []string
	var harness *mount.PageHarness
	return Outputs{
		InstallPageHarness: func(value mount.PageHarness) error {
			if harness != nil {
				return errors.New("page harness already installed")
			}
			if len(value.Script) == 0 || value.Head == "" {
				return errors.New("incomplete page harness")
			}
			harness = &value
			return nil
		},
		SetFrameAncestors: func(origins []string) { ancestors = origins },
		Router: func(h *handlers.Handlers) http.Handler {
			h.PageHarness = harness
			h.FrameAncestors = ancestors
			return router.New(h, in.CurrentConfig)
		},
	}, nil
}
