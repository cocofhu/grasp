// Package proposal declares tools that return a pending user decision.
package proposal

import (
	"github.com/cocofhu/grasp/internal/agentcapabilities"
	"github.com/cocofhu/grasp/internal/lang"
	"github.com/cocofhu/grasp/internal/mcp/toolreg/api"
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
func workspaceSpec(l lang.Tag) map[string]any {
	str := map[string]any{"type": "string"}
	repo := object(map[string]any{"projectId": str, "baseRef": str, "branch": str}, "projectId")
	return map[string]any{"description": prompts.Text(l, prompts.ToolSpecWorkspaceCreate, nil), "inputSchema": object(map[string]any{
		"requestId": str, "name": str, "branch": str, "repos": map[string]any{"type": "array", "items": repo},
	}, "name")}
}
func handoffSpec(l lang.Tag) map[string]any {
	str := map[string]any{"type": "string"}
	return map[string]any{"description": prompts.Text(l, prompts.ToolSpecAgentHandoff, nil), "inputSchema": object(map[string]any{
		"requestId": str, "agentName": str, "spaceId": str, "workspaceProposalId": str, "prompt": str,
	}, "agentName", "prompt")}
}
