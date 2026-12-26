package mcp

import (
	"context"
	"strings"

	"github.com/cocofhu/grasp/kernel/i18n"
	grantsapi "github.com/cocofhu/grasp/plugins/agent/api/grants"
	toolapi "github.com/cocofhu/grasp/plugins/agent/api/tool"
	mcpmsg "github.com/cocofhu/grasp/plugins/mcp/messages"
)

// ToolSetPreview registers a port or external URL preview for the active session.
func (h *Host) ToolSetPreview(ctx context.Context, call toolapi.Invocation) (string, bool) {
	sessionID, token, args := call.SessionID, call.Token, call.Arguments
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
	path, isString := args["path"].(string)
	if _, supplied := args["path"]; supplied && (!isString || hasURL) {
		return "set_preview failed: path must be a string used with port", true
	}
	label := asString(args["label"])
	if hasURL {
		display, err := h.setPreviewURL(ctx, sessionID, urlRaw, label)
		if err != nil {
			return "set_preview failed: " + toolMessage(err), true
		}
		return toolPrompt(mcpmsg.McpPreviewURLOk, i18n.Args{"URL": display}), false
	}
	port, err := parsePreviewPort(portRaw)
	if err != nil {
		return "set_preview failed: " + toolMessage(err), true
	}
	reg, err := h.setPreviewPort(ctx, sessionID, port, label, path)
	if err != nil {
		return "set_preview failed: " + toolMessage(err), true
	}
	return previewPortResult(i18n.EN, reg), false
}
