// Package changes is the built-in workspace changes feature plugin.
package changes

import (
	changesapi "github.com/cocofhu/grasp/internal/changes/api"
	"github.com/cocofhu/grasp/internal/plugin"
)

type feature struct{}

// Plugin returns the workspace changes plugin for the generated registry.
func Plugin() plugin.Plugin { return feature{} }

// Name matches the plugin directory and profiles/full.yaml entry.
func (feature) Name() string { return "workspace-changes" }

// Register turns on turn snapshots and the change views of the core
// changes module, which keeps its tables and capture rules.
func (feature) Register(h *plugin.Host) error {
	return changesapi.Feature.Provide(h, changesapi.Enabled{})
}
