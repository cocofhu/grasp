package mcp

import (
	"github.com/cocofhu/grasp/internal/lang"
	grantsapi "github.com/cocofhu/grasp/plugins/agent/api/grants"
	toolapi "github.com/cocofhu/grasp/plugins/agent/api/tool"
)

func (h *Host) ToolsListGeneration(id string) int {
	h.mu.RLock()
	defer h.mu.RUnlock()
	return h.toolsListGen[id]
}

// A provider is visible only when both the agent grant and its backing
// service are available. The dispatch path verifies the same permissions.
func (h *Host) listedTools(id string) []map[string]any {
	caps, l := h.ActiveCaps(id), lang.EN
	h.mu.RLock()
	history, files, workspaceTool := h.conversationHistory, h.artifactFiles, h.workspaceTool
	h.mu.RUnlock()
	list := make([]map[string]any, 0)
	for _, group := range []toolapi.Group{toolapi.Base, toolapi.Files, toolapi.Conversation} {
		for _, tool := range h.tools.Group(group) {
			name := string(tool.Name)
			if !caps.HasTool(name) {
				continue
			}
			switch group {
			case toolapi.Files:
				if files == nil {
					continue
				}
			case toolapi.Conversation:
				if history == nil || name == string(toolNameReadReference) && h.referenceReader() == nil {
					continue
				}
			default:
				if workspaceTool == nil && (name == string(grantsapi.WorkspaceToolCreate) || name == string(grantsapi.WorkspaceToolHandoff)) {
					continue
				}
			}
			if schema := tool.Describe(l); schema != nil {
				list = append(list, schema)
			}
		}
	}
	return list
}
