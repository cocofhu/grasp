package mcp

import (
	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/prompts"
)

// PageArtifactName is the reserved single-file HTML page product.
const PageArtifactName = "page.html"

func toolAllowed(caps *models.AgentCapabilities, tool string) bool { return caps.HasTool(tool) }

func (h *Host) toolDeniedMsg(sessionID, tool string) string {
	return h.text(sessionID, prompts.McpToolDenied, prompts.Args{"Tool": tool})
}
