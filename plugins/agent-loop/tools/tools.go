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
	props := map[string]any{
		"requestId":       map[string]any{"type": "string", "maxLength": 128},
		"agentName":       map[string]any{"type": "string", "minLength": 1},
		"targetSessionId": map[string]any{"type": "string", "minLength": 1, "maxLength": 64},
		"workspaceMode":   map[string]any{"type": "string", "enum": []workspaceapi.WorkspaceMode{workspaceapi.WorkspaceInherit, workspaceapi.WorkspaceIsolate}},
		"prompt":          map[string]any{"type": "string", "minLength": 1, "maxLength": grants.HandoffPromptLimit},
	}
	description := agentloopmsg.ToolSpecAgentHandoffTaskOnly
	if grants.IsGrantable(grants.ToolShareArtifact) {
		description = agentloopmsg.ToolSpecAgentHandoff
		props["artifacts"] = map[string]any{
			"type": "array", "minItems": 1, "maxItems": grants.HandoffArtifactLimit, "uniqueItems": true,
			"items": workspaceapi.WorkspaceObject(map[string]any{
				"artifactId": map[string]any{"type": "string", "minLength": 1, "maxLength": 191},
				"revision":   map[string]any{"type": "integer", "minimum": 1},
			}, "artifactId", "revision"),
		}
	}
	schema := workspaceapi.WorkspaceObject(props, "prompt")
	schema["oneOf"] = []map[string]any{
		{"required": []string{"agentName"}},
		{"required": []string{"targetSessionId"}},
	}
	schema["not"] = map[string]any{"required": []string{"targetSessionId", "workspaceMode"}}
	return map[string]any{"description": i18n.Text(l, description, nil), "inputSchema": schema}
}
