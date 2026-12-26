// Package desktopbrowser attaches the sandbox desktop after project recovery.
package desktopbrowser

import (
	"context"
	"errors"
	"sync/atomic"

	"github.com/rs/zerolog/log"

	"github.com/cocofhu/grasp/kernel/lifecycle"
	"github.com/cocofhu/grasp/kernel/registry"
	"github.com/cocofhu/grasp/plugins/desktop-browser/browser"
	"github.com/cocofhu/grasp/plugins/desktop-browser/settings"
	previewtypes "github.com/cocofhu/grasp/plugins/mcp/api/preview"
	"github.com/cocofhu/grasp/plugins/sandbox/gateway"
)

type Inputs struct {
	Manager func() *gateway.Manager                    `cap:"sandbox.manager"`
	Bind    func(previewtypes.Desktop) (func(), error) `cap:"mcp.preview-desktop"`
}

// Viewer resolves the currently running service for HTTP upgrades.
type Viewer func() *browser.Service

func (v Viewer) Active() bool { return v() != nil }

type Outputs struct {
	Browser Viewer `cap:"desktop-browser.service"`
}

// Register keeps the desktop unavailable until the display hook is bound.
// The router is built before project workers start and can outlive them.
func Register(env registry.Env, in Inputs) (Outputs, error) {
	var cfg settings.Config
	if err := env.DecodeConfig(&cfg); err != nil {
		return Outputs{}, err
	}
	cfg.SetDefaults()
	var current atomic.Pointer[browser.Service]
	env.OnStart(func(context.Context) (lifecycle.Stop, error) {
		manager := in.Manager()
		if manager == nil {
			return nil, errors.New("desktop requires an open sandbox manager")
		}
		desktop := browser.New(manager, browser.Config{
			MaxTabs: cfg.MaxTabs, MaxTabsPerContainer: cfg.MaxTabsPerContainer,
			TabIdleTTL: cfg.TabIdleTTL(), ContainerIdleTTL: cfg.ContainerIdleTTL(), DesktopIdleTTL: cfg.DesktopIdleTTL(),
		})
		desktop.Start()
		unbind, err := in.Bind(desktop)
		if err != nil {
			desktop.Stop()
			return nil, err
		}
		current.Store(desktop)
		log.Info().Int("max_tabs", cfg.MaxTabs).Msg("in-sandbox vnc preview enabled")
		return func(context.Context) error {
			current.Store(nil)
			unbind()
			desktop.Stop()
			return nil
		}, nil
	})
	return Outputs{Browser: current.Load}, nil
}
