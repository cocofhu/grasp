// Package workspacechanges is the built-in workspace changes feature plugin.
package workspacechanges

import (
	"github.com/cocofhu/grasp/internal/plugin"
	changesapi "github.com/cocofhu/grasp/internal/workspacechanges/api"
)

type feature struct{}

// Plugin returns the workspace changes plugin for the generated registry.
func Plugin() plugin.Plugin { return feature{} }

// Name matches the plugin directory and plugins.yaml entry.
func (feature) Name() string { return "workspace-changes" }

// Register turns on turn snapshots and the change views of the core
// workspacechanges module, which keeps its tables and capture rules.
func (feature) Register(h *plugin.Host) error {
	return changesapi.Feature.Provide(h, changesapi.Enabled{})
}
