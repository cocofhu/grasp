// Package pageharness installs the optional HTML preview toolbar.
package pageharness

import (
	_ "embed"

	"github.com/cocofhu/grasp/kernel/registry"
	"github.com/cocofhu/grasp/plugins/http/mount"
)

//go:embed assets/preview-pick.js
var script []byte

type Inputs struct {
	Drawers []mount.DrawerFactory         `parts:"true"`
	Install func(mount.PageHarness) error `cap:"http.page-harness"`
}

type Outputs struct{}

// Register supplies the same script to the platform and the preview origin.
func Register(_ registry.Env, in Inputs) (Outputs, error) {
	value := mount.PageHarness{
		Head: func(webEnabled bool) string {
			if webEnabled {
				return `<script defer data-grasp-web src="/preview-pick.js"></script>`
			}
			return `<script defer src="/preview-pick.js"></script>`
		},
		Script: script,
	}
	if len(in.Drawers) > 0 {
		value.NewDrawer = in.Drawers[0]
	}
	return Outputs{}, in.Install(value)
}
