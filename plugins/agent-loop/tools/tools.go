// Package tools binds the MCP actions and descriptions owned by the agent-loop plugin.
package tools

import (
	"github.com/cocofhu/grasp/kernel/i18n"
	agentloopmsg "github.com/cocofhu/grasp/plugins/agent-loop/messages"
	"github.com/cocofhu/grasp/plugins/agent/api/grants"
	toolapi "github.com/cocofhu/grasp/plugins/agent/api/tool"
	workspaceapi "github.com/cocofhu/grasp/plugins/projects/workspaces/api/workspace"
)

type Host interface {
	WorkspaceHandler(string) toolapi.Handler
}

func Bind(host Host) []toolapi.Tool {
	return declarations(host.WorkspaceHandler("agent_handoff"))
}

func declarations(handoff toolapi.Handler) []toolapi.Tool {
	return []toolapi.Tool{
		{Name: "agent_handoff", Group: toolapi.Base, Call: handoff, Metadata: handoffSpec},
	}
}

func handoffSpec(l i18n.Tag) map[string]any {
	str := map[string]any{"type": "string"}

	return map[string]any{"description": i18n.Text(l, agentloopmsg.ToolSpecAgentHandoff, nil), "inputSchema": workspaceapi.WorkspaceObject(map[string]any{
		"requestId": str, "agentName": str, "workspaceMode": map[string]any{"type": "string", "enum": []workspaceapi.WorkspaceMode{workspaceapi.WorkspaceInherit, workspaceapi.WorkspaceIsolate}, "default": workspaceapi.WorkspaceInherit},
		"prompt": map[string]any{"type": "string", "minLength": 1, "maxLength": grants.HandoffPromptLimit},
	}, "agentName", "prompt")}
}
