package main

import (
	"github.com/cocofhu/grasp/internal/handlers"
	"github.com/cocofhu/grasp/internal/lang"
	"github.com/cocofhu/grasp/internal/mcp"
	"github.com/cocofhu/grasp/internal/models"
	preview "github.com/cocofhu/grasp/internal/preview"
)

// Resolve the agent grant from the current session after a process restart.
func wireArtifactMCPPersistence(host *mcp.Host, h *handlers.Handlers, preview *preview.Service) {
	host.SetActiveNodeSource(h.WithDoctorSessions(func(id string) (string, *models.AgentCapabilities, lang.Tag, bool) {
		_, caps, l, ok := preview.SoloMCPBinding(id)
		return models.SoloNodeID, caps, l, ok
	}))
}
