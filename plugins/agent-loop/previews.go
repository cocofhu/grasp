package agentloop

import (
	"github.com/rs/zerolog/log"

	"github.com/cocofhu/grasp/plugins/agent-loop/browser"
	"github.com/cocofhu/grasp/plugins/agent-loop/preview"
)

// PreviewSandbox is available after the project has reconciled its sandboxes.
type PreviewSandbox interface {
	browser.Sandbox
	preview.Runtime
}

// Each project owns its desktop sweeper and stops it before sandbox teardown.
func (p *Project) openPreview(manager PreviewSandbox) (*browser.Service, *preview.Service) {
	in := p.in
	cfg := in.Browser
	desktop := browser.New(manager, browser.Config{
		MaxTabs:             cfg.MaxTabs,
		MaxTabsPerContainer: cfg.MaxTabsPerContainer,
		TabIdleTTL:          cfg.TabIdleTTL(),
		ContainerIdleTTL:    cfg.ContainerIdleTTL(),
		DesktopIdleTTL:      cfg.DesktopIdleTTL(),
	})
	desktop.Start()
	log.Info().Int("max_tabs", cfg.MaxTabs).Msg("in-sandbox vnc preview enabled")

	service := preview.New(in.DB, manager, preview.Options{
		Agents: in.Catalog, Allocation: p.access.Allocation, PinPreview: in.ExecutionRecords.Active.PinPreview,
		ShowDesktopURL: desktop.ShowURL,
	})
	in.MCP.SetPreviewStore(service)
	in.MCP.SetPreviewSandboxOps(service)
	return desktop, service
}
