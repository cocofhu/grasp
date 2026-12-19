// Package workspace declares the independently authorized workspace and handoff tools.
package workspace

import (
	"github.com/cocofhu/grasp/internal/agentcapabilities"
	"github.com/cocofhu/grasp/internal/lang"
	"github.com/cocofhu/grasp/internal/mcp/toolreg/api"
	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/prompts"
)

func Tools(workspace, handoff api.Handler) []api.Tool {
	return []api.Tool{
		{Name: agentcapabilities.ToolWorkspaceCreate, Group: api.Base, Call: workspace, Metadata: workspaceSpec},
		{Name: agentcapabilities.ToolAgentHandoff, Group: api.Base, Call: handoff, Metadata: handoffSpec},
	}
}
func object(props map[string]any, required ...string) map[string]any {
	return map[string]any{"type": "object", "additionalProperties": false, "properties": props, "required": required}
}
func workspaceProperties() map[string]any {
	str := map[string]any{"type": "string"}
	repo := object(map[string]any{
		"repositoryId": str, "baseRef": str, "branch": str, "required": map[string]any{"type": "boolean", "default": true},
	}, "repositoryId")
	return map[string]any{
		"requestId": str, "name": str, "branch": str, "repos": map[string]any{"type": "array", "items": repo},
	}
}
func workspaceSpec(l lang.Tag) map[string]any {
	return map[string]any{"description": prompts.Text(l, prompts.ToolSpecWorkspaceCreate, nil), "inputSchema": object(workspaceProperties(), "name")}
}
func handoffSpec(l lang.Tag) map[string]any {
	str := map[string]any{"type": "string"}
	workspace := workspaceProperties()
	delete(workspace, "requestId")
	return map[string]any{"description": prompts.Text(l, prompts.ToolSpecAgentHandoff, nil), "inputSchema": object(map[string]any{
		"requestId": str, "agentName": str, "spaceId": str, "workspace": object(workspace, "name"),
		"prompt": map[string]any{"type": "string", "minLength": 1, "maxLength": models.HandoffPromptLimit},
	}, "agentName", "prompt")}
}
