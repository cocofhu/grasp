// Package changes is the built-in workspace changes feature plugin.
package changes

import (
	"context"
	"errors"

	"github.com/cocofhu/grasp/internal/worktree/api/capture"
	"github.com/cocofhu/grasp/kernel/lifecycle"
	"github.com/cocofhu/grasp/kernel/registry"
	"github.com/cocofhu/grasp/plugins/workspace-changes/internal/app"
)

type feature struct{}

// Plugin returns the workspace changes plugin for the generated registry.
func Plugin() registry.Plugin { return feature{} }

// Name matches the plugin directory and profiles/full.yaml entry.
func (feature) Name() string { return "workspace-changes" }

// Register binds archive retention and cleanup to the selected product.
func (feature) Register(h *registry.Host) error {
	in, ok := capture.Workspace.Get(h)
	if !ok || in.DB == nil || in.LockSpace == nil {
		return errors.New("workspace changes requires storage and workspace ownership")
	}
	m := New(in.DB, in.MaxBytes, Owners{LockSpace: in.LockSpace, Members: in.Members})
	h.OnStart(func(ctx context.Context) (lifecycle.Stop, error) {
		m.Start(ctx)
		return m.Close, nil
	})
	return capture.Observers.Provide(h, capture.Hooks{Reader: m.Reader(), Bind: m.Bind, Retire: app.RetireSpaces})
}
