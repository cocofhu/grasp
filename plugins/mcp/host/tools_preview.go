package mcp

import (
	"strings"

	"github.com/cocofhu/grasp/kernel/i18n"
	grantsapi "github.com/cocofhu/grasp/plugins/agent/api/grants"
	mcpmsg "github.com/cocofhu/grasp/plugins/mcp/messages"
)

// toolSetPreview registers a port or external URL preview for the active session.
func (h *Host) ToolSetPreview(sessionID, token string, args map[string]any) (string, bool) {
	if !h.authorize(sessionID, token) {
		return "set_preview failed: " + toolMessage(ErrUnauthorized), true
	}
	if !h.sessionToolAllowed(sessionID, grantsapi.ToolSetPreview) {
		return h.toolDeniedMsg(sessionID, "set_preview"), true
	}
	portRaw, hasPort := args["port"]
	urlRaw := strings.TrimSpace(asString(args["url"]))
	hasURL := urlRaw != ""
	if hasPort == hasURL {
		return toolPrompt(mcpmsg.McpPreviewPortOrURL, nil), true
	}
	label := asString(args["label"])
	if hasURL {
		display, err := h.setPreviewURL(sessionID, urlRaw, label)
		if err != nil {
			return "set_preview failed: " + toolMessage(err), true
		}
		return toolPrompt(mcpmsg.McpPreviewURLOk, i18n.Args{"URL": display}), false
	}
	port, err := parsePreviewPort(portRaw)
	if err != nil {
		return "set_preview failed: " + toolMessage(err), true
	}
	reg, err := h.setPreviewPort(sessionID, port, label)
	if err != nil {
		return "set_preview failed: " + toolMessage(err), true
	}
	return previewPortResult(i18n.EN, port, reg), false
}
