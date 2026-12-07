// Package outcome binds the outcome MCP tools.
package outcome

import (
	"github.com/cocofhu/grasp/internal/lang"
	"github.com/cocofhu/grasp/internal/mcp/toolreg/api"
	"github.com/cocofhu/grasp/internal/prompts"
)

// Actions supplies each tool’s existing operation.
type Actions struct {
	NodeComplete api.Handler
}

func Tools(actions Actions) []api.Tool {
	return []api.Tool{
		{Name: "node_complete", Group: api.Base, Call: actions.NodeComplete, WorkflowOnly: true, Metadata: declareNodeComplete},
	}
}

func declareNodeComplete(l lang.Tag) map[string]any {
	d := func(k prompts.Key) string { return prompts.Text(l, k, nil) }
	return map[string]any{

		"description": d(prompts.ToolSpecNodeComplete),
		"inputSchema": map[string]any{
			"type": "object",
			"properties": map[string]any{
				"status":  api.StringProperty(d(prompts.ToolSpecNodeCompleteStatus)),
				"summary": api.StringProperty(d(prompts.ToolSpecNodeCompleteSummary)),
				"error":   api.StringProperty(d(prompts.ToolSpecNodeCompleteError)),
				"handoff": api.StringProperty(d(prompts.ToolSpecNodeCompleteHandoff)),
				"outputs": map[string]any{
					"type":        "object",
					"description": d(prompts.ToolSpecNodeCompleteOutputs),
				},
				"checks": api.ObjectList(d(prompts.ToolSpecNodeCompleteChecks), map[string]any{
					"name":   api.StringProperty(d(prompts.ToolSpecNodeCompleteChecksItemName)),
					"passed": map[string]any{"type": "boolean", "description": d(prompts.ToolSpecNodeCompleteChecksItemPassed)},
					"detail": api.StringProperty(d(prompts.ToolSpecOptionalDescription)),
				}, "name", "passed"),
			},
			"required": []string{"status"},
		},
	}
}
