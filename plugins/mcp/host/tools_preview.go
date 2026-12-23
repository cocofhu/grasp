package mcp

import (
	"strings"

	"github.com/cocofhu/grasp/internal/lang"
	"github.com/cocofhu/grasp/internal/prompts"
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
		return toolPrompt(mcpmsg.McpPreviewURLOk, prompts.Args{"URL": display}), false
	}
	port, err := parsePreviewPort(portRaw)
	if err != nil {
		return "set_preview failed: " + toolMessage(err), true
	}
	reg, err := h.setPreviewPort(sessionID, port, label)
	if err != nil {
		return "set_preview failed: " + toolMessage(err), true
	}
	return previewPortResult(lang.EN, port, reg), false
}

// toolSetArtifactPreview pins an existing artifact as the preview.
func (h *Host) ToolSetArtifactPreview(sessionID, token string, args map[string]any) (string, bool) {
	if !h.authorize(sessionID, token) {
		return "set_artifact_preview failed: " + toolMessage(ErrUnauthorized), true
	}
	if !h.sessionToolAllowed(sessionID, grantsapi.ToolSetArtifactPreview) {
		return h.toolDeniedMsg(sessionID, "set_artifact_preview"), true
	}
	aname := strings.TrimSpace(asString(args["name"]))
	if aname == "" {
		return "set_artifact_preview failed: 'name' is required", true
	}
	if h.store == nil {
		return h.toolDeniedMsg(sessionID, "set_artifact_preview"), true
	}
	if _, ok := h.store.Get(sessionID, aname); !ok {
		return toolPrompt(mcpmsg.McpArtifactPreviewMissing, prompts.Args{"Name": aname}), true
	}
	h.mu.RLock()
	hook := h.artifactPreview
	h.mu.RUnlock()
	if hook != nil {
		if err := hook(sessionID, aname); err != nil {
			return "set_artifact_preview failed: " + toolMessage(err), true
		}
	} else {
		return toolPrompt(mcpmsg.McpArtifactPreviewConversationUnavailable, nil), true
	}
	return toolPrompt(mcpmsg.McpArtifactPreviewOk, prompts.Args{"Name": aname}), false
}
