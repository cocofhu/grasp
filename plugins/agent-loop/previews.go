package agentloop

import (
	"errors"
	"sync"

	"github.com/rs/zerolog/log"

	"github.com/cocofhu/grasp/kernel/registry"
	"github.com/cocofhu/grasp/plugins/agent-loop/browser"
	"github.com/cocofhu/grasp/plugins/agent-loop/preview"
)

// StartPreview binds the app proxy after reconciliation. Its registrations
// belong to the database and survive release of the local MCP bindings.
func (p *Project) StartPreview(manager preview.Runtime) (*preview.Service, func(), error) {
	if p.sessions == nil || registry.IsNil(manager) {
		return nil, nil, errors.New("preview requires open project sessions and a sandbox manager")
	}
	if !p.previewStarted.CompareAndSwap(false, true) {
		return nil, nil, errors.New("preview already started")
	}
	in := p.in
	service := preview.New(in.DB, manager, preview.Options{
		Agents: in.Catalog, Allocation: p.access.Allocation,
	})
	in.MCP.SetPreviewStore(service)
	in.MCP.SetPreviewSandboxOps(service)
	return service, sync.OnceFunc(func() {
		in.MCP.SetPreviewSandboxOps(nil)
		in.MCP.SetPreviewStore(nil)
		p.previewStarted.Store(false)
	}), nil
}

// StartDesktop owns the sweeper and the optional set_preview display hook.
func (p *Project) StartDesktop(manager browser.Sandbox) (*browser.Service, func(), error) {
	if p.sessions == nil || registry.IsNil(manager) {
		return nil, nil, errors.New("desktop requires open project sessions and a sandbox manager")
	}
	cfg := p.in.Browser
	desktop := browser.New(manager, browser.Config{
		MaxTabs:             cfg.MaxTabs,
		MaxTabsPerContainer: cfg.MaxTabsPerContainer,
		TabIdleTTL:          cfg.TabIdleTTL(),
		ContainerIdleTTL:    cfg.ContainerIdleTTL(),
		DesktopIdleTTL:      cfg.DesktopIdleTTL(),
	})
	desktop.Start()
	unbind, err := p.in.MCP.BindPreviewDesktop(desktop)
	if err != nil {
		desktop.Stop()
		return nil, nil, err
	}
	log.Info().Int("max_tabs", cfg.MaxTabs).Msg("in-sandbox vnc preview enabled")
	return desktop, func() {
		unbind()
		desktop.Stop()
	}, nil
}
