// Package tools binds the MCP actions and descriptions owned by the agent-loop plugin.
package tools

import (
	"github.com/cocofhu/grasp/internal/lang"
	"github.com/cocofhu/grasp/internal/prompts"
	agentloopmsg "github.com/cocofhu/grasp/plugins/agent-loop/messages"
	"github.com/cocofhu/grasp/plugins/agent/api/grants"
	toolapi "github.com/cocofhu/grasp/plugins/agent/api/tool"
	workspaceapi "github.com/cocofhu/grasp/plugins/projects/workspaces/api/workspace"
)

type Host interface {
	WorkspaceHandler(string) toolapi.Handler
	ToolSetPreview(string, string, map[string]any) (string, bool)
}
type actions struct {
	AgentHandoff toolapi.Handler
	SetPreview   toolapi.Handler
}

func Bind(host Host) []toolapi.Tool {
	return declarations(actions{
		AgentHandoff: host.WorkspaceHandler("agent_handoff"),
		SetPreview:   toolapi.Bind(host.ToolSetPreview),
	})
}

func declarations(actions actions) []toolapi.Tool {
	return []toolapi.Tool{
		{Name: "agent_handoff", Group: toolapi.Base, Call: actions.AgentHandoff, Metadata: handoffSpec},
		{Name: "set_preview", Group: toolapi.Base, Call: actions.SetPreview, Metadata: declareSetPreview},
	}
}
func handoffSpec(l lang.Tag) map[string]any {
	str := map[string]any{"type": "string"}

	return map[string]any{"description": prompts.Text(l, agentloopmsg.ToolSpecAgentHandoff, nil), "inputSchema": workspaceapi.WorkspaceObject(map[string]any{
		"requestId": str, "agentName": str, "workspaceMode": map[string]any{"type": "string", "enum": []workspaceapi.WorkspaceMode{workspaceapi.WorkspaceInherit, workspaceapi.WorkspaceIsolate}, "default": workspaceapi.WorkspaceInherit},
		"prompt": map[string]any{"type": "string", "minLength": 1, "maxLength": grants.HandoffPromptLimit},
	}, "agentName", "prompt")}
}

func declareSetPreview(l lang.Tag) map[string]any {
	d := func(k prompts.Key) string { return prompts.Text(l, k, nil) }
	return map[string]any{

		"description": d(agentloopmsg.ToolSpecSetPreview),
		"inputSchema": map[string]any{
			"type": "object",
			"properties": map[string]any{
				"port":  map[string]any{"type": "integer", "description": d(agentloopmsg.ToolSpecSetPreviewPort)},
				"url":   toolapi.StringProperty(d(agentloopmsg.ToolSpecSetPreviewURL)),
				"label": toolapi.StringProperty(d(agentloopmsg.ToolSpecSetPreviewLabel)),
			},
		},
	}
}
