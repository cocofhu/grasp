package main

import (
	preview "github.com/cocofhu/grasp/internal/preview"

	"github.com/cocofhu/grasp/internal/lang"
	"github.com/cocofhu/grasp/internal/mcp"
	"github.com/cocofhu/grasp/internal/models"
)

// Resolve the agent grant from the current session after a process restart.
func wireArtifactMCPPersistence(host *mcp.Host, preview *preview.Service) {
	host.SetActiveNodeSource(func(id string) (string, *models.AgentCapabilities, lang.Tag, bool) {
		_, caps, l, ok := preview.SoloMCPBinding(id)
		return models.SoloNodeID, caps, l, ok
	})
}
