package main

import (
	"github.com/cocofhu/grasp/internal/lang"
	"github.com/cocofhu/grasp/internal/models"
	preview "github.com/cocofhu/grasp/plugins/agent-loop/preview"
	"github.com/cocofhu/grasp/plugins/http/handlers"
	mcp "github.com/cocofhu/grasp/plugins/mcp/host"
)

// Resolve the agent grant from the current session after a process restart.
func wireArtifactMCPPersistence(host *mcp.Host, h *handlers.Handlers, preview *preview.Service) {
	host.SetSessionSource(h.WithDoctorSessions(func(id string) (*models.AgentCapabilities, lang.Tag, bool) {
		_, caps, l, ok := preview.ConversationMCPBinding(id)
		return caps, l, ok
	}))
}
