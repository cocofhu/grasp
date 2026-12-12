package mcp

import (
	"strings"

	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/prompts"
)

// toolSetPreview registers a port or external URL preview for the active node.
func (h *Host) toolSetPreview(runID, token string, args map[string]any) (string, bool) {
	if !h.authorize(runID, token) {
		return "set_preview failed: " + h.message(runID, ErrUnauthorized), true
	}
	if !h.nodeToolAllowed(runID, models.ToolSetPreview) {
		return h.toolDeniedMsg(runID, "set_preview"), true
	}
	portRaw, hasPort := args["port"]
	urlRaw := strings.TrimSpace(asString(args["url"]))
	hasURL := urlRaw != ""
	if hasPort == hasURL {
		return h.text(runID, prompts.McpPreviewPortOrURL, nil), true
	}
	label := asString(args["label"])
	nodeID, _ := h.previewNode(runID)
	if hasURL {
		display, err := h.setPreviewURL(runID, nodeID, urlRaw, label)
		if err != nil {
			return "set_preview failed: " + h.message(runID, err), true
		}
		return h.text(runID, prompts.McpPreviewURLOk, prompts.Args{"URL": display}), false
	}
	port, err := parsePreviewPort(portRaw)
	if err != nil {
		return "set_preview failed: " + h.message(runID, err), true
	}
	reg, err := h.setPreviewPort(runID, nodeID, port, label)
	if err != nil {
		return "set_preview failed: " + h.message(runID, err), true
	}
	return previewPortResult(h.ActiveLanguage(runID), port, reg), false
}

// toolSetArtifactPreview pins an existing artifact as the preview.
func (h *Host) toolSetArtifactPreview(runID, token string, args map[string]any) (string, bool) {
	if !h.authorize(runID, token) {
		return "set_artifact_preview failed: " + h.message(runID, ErrUnauthorized), true
	}
	if !h.nodeToolAllowed(runID, models.ToolSetArtifactPreview) {
		return h.toolDeniedMsg(runID, "set_artifact_preview"), true
	}
	aname := strings.TrimSpace(asString(args["name"]))
	if aname == "" {
		return "set_artifact_preview failed: 'name' is required", true
	}
	if _, ok := h.store.Get(runID, aname); !ok {
		return h.text(runID, prompts.McpArtifactPreviewMissing, prompts.Args{"Name": aname}), true
	}
	nodeID, solo := h.previewNode(runID)
	h.mu.RLock()
	hook := h.artifactPreview
	if solo {
		hook = h.soloArtifactPreview
	}
	h.mu.RUnlock()
	if hook != nil {
		if err := hook(runID, nodeID, aname); err != nil {
			return "set_artifact_preview failed: " + h.message(runID, err), true
		}
	} else if solo {
		return h.text(runID, prompts.McpArtifactPreviewSoloUnavailable, nil), true
	}
	return h.text(runID, prompts.McpArtifactPreviewOk, prompts.Args{"Name": aname}), false
}

func (h *Host) previewNode(runID string) (string, bool) {
	h.mu.RLock()
	workflow := h.workflowPreview
	h.mu.RUnlock()
	if workflow != nil && workflow(runID) {
		return models.SoloNodeID, true
	}
	return h.ActiveNode(runID), strings.HasPrefix(runID, models.SoloArtifactRunPrefix)
}
