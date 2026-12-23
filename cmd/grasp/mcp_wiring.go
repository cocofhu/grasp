package main

import (
	preview "github.com/cocofhu/grasp/plugins/agent-loop/preview"
	"github.com/cocofhu/grasp/plugins/agent/api/grants"
	"github.com/cocofhu/grasp/plugins/http/handlers"
	mcp "github.com/cocofhu/grasp/plugins/mcp/host"
)

// Resolve the agent grant from the current session after a process restart.
func wireArtifactMCPPersistence(host *mcp.Host, h *handlers.Handlers, preview *preview.Service) {
	host.SetSessionSource(h.WithDoctorSessions(func(id string) (*grants.AgentCapabilities, bool) {
		_, caps, ok := preview.ConversationMCPBinding(id)
		return caps, ok
	}))
}
