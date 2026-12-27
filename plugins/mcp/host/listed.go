package mcp

import (
	"github.com/cocofhu/grasp/kernel/i18n"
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
	return h.listFor(h.ActiveCaps(id))
}

// PlatformTools describes the installed subset for native clients that
// discover tools during Worker preparation. It never grants execution.
func (h *Host) PlatformTools(caps *grantsapi.AgentCapabilities) []map[string]any {
	if h.catalog() == nil || caps == nil {
		return nil
	}
	return h.listFor(runnerCapabilities(caps))
}

func (h *Host) listFor(caps *grantsapi.AgentCapabilities) []map[string]any {
	l := i18n.EN
	list := make([]map[string]any, 0)
	for _, group := range []toolapi.Group{toolapi.Base, toolapi.Files, toolapi.Conversation} {
		for _, tool := range h.tools.Group(group) {
			name := string(tool.Name)
			if !caps.HasTool(name) {
				continue
			}
			if schema := tool.Describe(l); schema != nil {
				list = append(list, schema)
			}
		}
	}
	return list
}
