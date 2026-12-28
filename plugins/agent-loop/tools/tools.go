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
	ListHandoffTargets toolapi.Handler `cap:"agent-loop.list-handoff-targets"`
	AgentHandoff       toolapi.Handler `cap:"agent-loop.agent-handoff"`
}

func Bind(in Inputs) []toolapi.Tool {
	return []toolapi.Tool{
		bind(toolapi.Tool{Name: grants.ToolAgentHandoff, Group: toolapi.Base, Call: in.AgentHandoff, Metadata: handoffSpec}),
		bind(toolapi.Tool{Name: grants.ToolListHandoffTargets, Group: toolapi.Base, Call: in.ListHandoffTargets, Metadata: targetsSpec, OmitBody: "handoff targets"}),
	}
}

func bind(tool toolapi.Tool) toolapi.Tool {
	if tool.Call == nil {
		tool.Metadata = nil
		tool.Call = func(context.Context, toolapi.Invocation) (string, bool) {
			return "workspace tool permission denied", true
		}
	}
	return tool
}

func targetsSpec(l i18n.Tag) map[string]any {
	return map[string]any{
		"description": i18n.Text(l, agentloopmsg.ToolSpecListHandoffTargets, nil),
		"inputSchema": map[string]any{
			"type": "object", "additionalProperties": false,
			"properties": map[string]any{
				"query": map[string]any{"type": "string", "maxLength": 128},
				"after": map[string]any{"type": "string", "maxLength": 64},
				"limit": map[string]any{"type": "integer", "minimum": 1, "maximum": 50, "default": 20},
			},
		},
	}
}

func handoffSpec(l i18n.Tag) map[string]any {
	str := map[string]any{"type": "string"}

	return map[string]any{"description": i18n.Text(l, agentloopmsg.ToolSpecAgentHandoff, nil), "inputSchema": workspaceapi.WorkspaceObject(map[string]any{
		"requestId": str, "agentName": str, "workspaceMode": map[string]any{"type": "string", "enum": []workspaceapi.WorkspaceMode{workspaceapi.WorkspaceInherit, workspaceapi.WorkspaceIsolate}, "default": workspaceapi.WorkspaceInherit},
		"prompt": map[string]any{"type": "string", "minLength": 1, "maxLength": grants.HandoffPromptLimit},
	}, "agentName", "prompt")}
}
