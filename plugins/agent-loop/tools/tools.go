// Package tools binds the MCP actions and descriptions owned by the agent-loop plugin.
package tools

import (
	"context"

	"github.com/cocofhu/grasp/kernel/i18n"
	agentloopmsg "github.com/cocofhu/grasp/plugins/agent-loop/messages"
	"github.com/cocofhu/grasp/plugins/agent/api/grants"
	toolapi "github.com/cocofhu/grasp/plugins/agent/api/tool"
	workspaceapi "github.com/cocofhu/grasp/plugins/projects/workspaces/api/workspace"
)

type Inputs struct {
	AgentHandoff toolapi.Handler `cap:"agent-loop.agent-handoff"`
}

func Bind(in Inputs) []toolapi.Tool {
	tool := toolapi.Tool{Name: grants.ToolAgentHandoff, Group: toolapi.Base, Call: in.AgentHandoff, Metadata: handoffSpec}
	if tool.Call == nil {
		tool.Metadata = nil
		tool.Call = func(context.Context, toolapi.Invocation) (string, bool) {
			return "workspace tool permission denied", true
		}
	}
	return []toolapi.Tool{tool}
}

func handoffSpec(l i18n.Tag) map[string]any {
	str := map[string]any{"type": "string"}

	return map[string]any{"description": i18n.Text(l, agentloopmsg.ToolSpecAgentHandoff, nil), "inputSchema": workspaceapi.WorkspaceObject(map[string]any{
		"requestId": str, "agentName": str, "workspaceMode": map[string]any{"type": "string", "enum": []workspaceapi.WorkspaceMode{workspaceapi.WorkspaceInherit, workspaceapi.WorkspaceIsolate}, "default": workspaceapi.WorkspaceInherit},
		"prompt": map[string]any{"type": "string", "minLength": 1, "maxLength": grants.HandoffPromptLimit},
	}, "agentName", "prompt")}
}
