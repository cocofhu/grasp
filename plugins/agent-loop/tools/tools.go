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

type Host interface {
	WorkspaceHandler(string) toolapi.Handler
	ToolSetPreview(context.Context, toolapi.Invocation) (string, bool)
}
type actions struct {
	AgentHandoff toolapi.Handler
	SetPreview   toolapi.Handler
}

func Bind(host Host) []toolapi.Tool {
	return declarations(actions{
		AgentHandoff: host.WorkspaceHandler("agent_handoff"),
		SetPreview:   host.ToolSetPreview,
	})
}

func declarations(actions actions) []toolapi.Tool {
	return []toolapi.Tool{
		{Name: "agent_handoff", Group: toolapi.Base, Call: actions.AgentHandoff, Metadata: handoffSpec},
		{Name: "set_preview", Group: toolapi.Base, Call: actions.SetPreview, Metadata: declareSetPreview},
	}
}
func handoffSpec(l i18n.Tag) map[string]any {
	str := map[string]any{"type": "string"}

	return map[string]any{"description": i18n.Text(l, agentloopmsg.ToolSpecAgentHandoff, nil), "inputSchema": workspaceapi.WorkspaceObject(map[string]any{
		"requestId": str, "agentName": str, "workspaceMode": map[string]any{"type": "string", "enum": []workspaceapi.WorkspaceMode{workspaceapi.WorkspaceInherit, workspaceapi.WorkspaceIsolate}, "default": workspaceapi.WorkspaceInherit},
		"prompt": map[string]any{"type": "string", "minLength": 1, "maxLength": grants.HandoffPromptLimit},
	}, "agentName", "prompt")}
}

func declareSetPreview(l i18n.Tag) map[string]any {
	d := func(k i18n.Key) string { return i18n.Text(l, k, nil) }
	return map[string]any{

		"description": d(agentloopmsg.ToolSpecSetPreview),
		"inputSchema": map[string]any{
			"type": "object",
			"properties": map[string]any{
				"port":  map[string]any{"type": "integer", "description": d(agentloopmsg.ToolSpecSetPreviewPort)},
				"path":  toolapi.StringProperty(d(agentloopmsg.ToolSpecSetPreviewPath)),
				"url":   toolapi.StringProperty(d(agentloopmsg.ToolSpecSetPreviewURL)),
				"label": toolapi.StringProperty(d(agentloopmsg.ToolSpecSetPreviewLabel)),
			},
		},
	}
}
