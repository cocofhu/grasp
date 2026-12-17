package runtime

import (
	"github.com/cocofhu/grasp/internal/models"
)

// ApplyPreviewEnv asks the gateway to 1:1-map a PREVIEW_PORT for Agents
// granted set_preview: previews are IP-direct, with the pick script injected
// by the in-sandbox proxy at a same-origin path. The headed browser and its
// screen always run; browser tools come only from the Agent's MCP config.
func ApplyPreviewEnv(env map[string]string, caps *models.AgentCapabilities) {
	if env == nil || !caps.CanPreview() {
		return
	}
	env["PREVIEW_DIRECT"] = "1"
	env["PREVIEW_AUTO_INJECT"] = "1"
	env["PREVIEW_PICK_SCRIPT_URL"] = "/__grasp/preview-pick.js"
}
