// Package tools binds the MCP actions and descriptions owned by the agent-loop plugin.
package tools

import (
	"github.com/cocofhu/grasp/internal/conversationwire"
	"github.com/cocofhu/grasp/internal/lang"
	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/prompts"
	"github.com/cocofhu/grasp/plugins/mcp/api"
)

type Host interface {
	WorkspaceHandler(string) api.Handler
	ToolSetPreview(string, string, map[string]any) (string, bool)
}
type actions struct {
	AgentHandoff api.Handler
	SetPreview   api.Handler
}

func Bind(host Host) []api.Tool {
	return declarations(actions{
		AgentHandoff: host.WorkspaceHandler("agent_handoff"),
		SetPreview:   api.Bind(host.ToolSetPreview),
	})
}

func declarations(actions actions) []api.Tool {
	return []api.Tool{
		{Name: "agent_handoff", Group: api.Base, Call: actions.AgentHandoff, Metadata: handoffSpec},
		{Name: "set_preview", Group: api.Base, Call: actions.SetPreview, Metadata: declareSetPreview},
	}
}
func handoffSpec(l lang.Tag) map[string]any {
	str := map[string]any{"type": "string"}

	return map[string]any{"description": prompts.Text(l, prompts.ToolSpecAgentHandoff, nil), "inputSchema": conversationwire.WorkspaceObject(map[string]any{
		"requestId": str, "agentName": str, "workspaceMode": map[string]any{"type": "string", "enum": []models.WorkspaceMode{models.WorkspaceInherit, models.WorkspaceIsolate}, "default": models.WorkspaceInherit},
		"prompt": map[string]any{"type": "string", "minLength": 1, "maxLength": models.HandoffPromptLimit},
	}, "agentName", "prompt")}
}

func declareSetPreview(l lang.Tag) map[string]any {
	d := func(k prompts.Key) string { return prompts.Text(l, k, nil) }
	return map[string]any{

		"description": d(prompts.ToolSpecSetPreview),
		"inputSchema": map[string]any{
			"type": "object",
			"properties": map[string]any{
				"port":  map[string]any{"type": "integer", "description": d(prompts.ToolSpecSetPreviewPort)},
				"url":   api.StringProperty(d(prompts.ToolSpecSetPreviewURL)),
				"label": api.StringProperty(d(prompts.ToolSpecSetPreviewLabel)),
			},
		},
	}
}
