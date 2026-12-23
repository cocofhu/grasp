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
func openPreview(in Inputs, manager PreviewSandbox) (*browser.Service, *preview.Service) {
	cfg := in.Config
	desktop := browser.New(manager, browser.Config{
		MaxTabs:             cfg.Browser.MaxTabs,
		MaxTabsPerContainer: cfg.Browser.MaxTabsPerContainer,
		TabIdleTTL:          cfg.TabIdleTTL(),
		ContainerIdleTTL:    cfg.ContainerIdleTTL(),
		DesktopIdleTTL:      cfg.DesktopIdleTTL(),
	})
	desktop.Start()
	log.Info().Int("max_tabs", cfg.Browser.MaxTabs).Msg("in-sandbox vnc preview enabled")

	service := preview.New(in.DB, manager, preview.Options{
		Agents: in.Catalog, Sessions: in.Records, CheckMembership: in.CheckMembership,
		ShowDesktopURL: desktop.ShowURL,
	})
	in.MCP.SetArtifactPreviewHook(service.PinConversationArtifact)
	in.MCP.SetPreviewStore(service)
	in.MCP.SetPreviewSandboxOps(service)
	return desktop, service
}
