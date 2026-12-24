package mcp

import (
	"github.com/cocofhu/grasp/kernel/i18n"
	grantsapi "github.com/cocofhu/grasp/plugins/agent/api/grants"
	mcpmsg "github.com/cocofhu/grasp/plugins/mcp/messages"
)

// PageArtifactName is the reserved single-file HTML page product.
const PageArtifactName = "page.html"

func toolAllowed(caps *grantsapi.AgentCapabilities, tool string) bool { return caps.HasTool(tool) }

func (h *Host) toolDeniedMsg(sessionID, tool string) string {
	return toolPrompt(mcpmsg.McpToolDenied, i18n.Args{"Tool": tool})
}
