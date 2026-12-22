package mcp

import (
	"strings"

	"github.com/cocofhu/grasp/internal/lang"

	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/prompts"
)

// toolSetPreview registers a port or external URL preview for the active session.
func (h *Host) ToolSetPreview(sessionID, token string, args map[string]any) (string, bool) {
	if !h.authorize(sessionID, token) {
		return "set_preview failed: " + h.message(sessionID, ErrUnauthorized), true
	}
	if !h.sessionToolAllowed(sessionID, models.ToolSetPreview) {
		return h.toolDeniedMsg(sessionID, "set_preview"), true
	}
	portRaw, hasPort := args["port"]
	urlRaw := strings.TrimSpace(asString(args["url"]))
	hasURL := urlRaw != ""
	if hasPort == hasURL {
		return h.text(sessionID, prompts.McpPreviewPortOrURL, nil), true
	}
	label := asString(args["label"])
	if hasURL {
		display, err := h.setPreviewURL(sessionID, urlRaw, label)
		if err != nil {
			return "set_preview failed: " + h.message(sessionID, err), true
		}
		return h.text(sessionID, prompts.McpPreviewURLOk, prompts.Args{"URL": display}), false
	}
	port, err := parsePreviewPort(portRaw)
	if err != nil {
		return "set_preview failed: " + h.message(sessionID, err), true
	}
	reg, err := h.setPreviewPort(sessionID, port, label)
	if err != nil {
		return "set_preview failed: " + h.message(sessionID, err), true
	}
	return previewPortResult(lang.EN, port, reg), false
}

// toolSetArtifactPreview pins an existing artifact as the preview.
func (h *Host) ToolSetArtifactPreview(sessionID, token string, args map[string]any) (string, bool) {
	if !h.authorize(sessionID, token) {
		return "set_artifact_preview failed: " + h.message(sessionID, ErrUnauthorized), true
	}
	if !h.sessionToolAllowed(sessionID, models.ToolSetArtifactPreview) {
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
		return h.text(sessionID, prompts.McpArtifactPreviewMissing, prompts.Args{"Name": aname}), true
	}
	h.mu.RLock()
	hook := h.artifactPreview
	h.mu.RUnlock()
	if hook != nil {
		if err := hook(sessionID, aname); err != nil {
			return "set_artifact_preview failed: " + h.message(sessionID, err), true
		}
	} else {
		return h.text(sessionID, prompts.McpArtifactPreviewConversationUnavailable, nil), true
	}
	return h.text(sessionID, prompts.McpArtifactPreviewOk, prompts.Args{"Name": aname}), false
}
