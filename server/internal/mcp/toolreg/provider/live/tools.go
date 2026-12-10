// Package live binds the live MCP tools.
package live

import (
	"github.com/cocofhu/grasp/internal/lang"
	"github.com/cocofhu/grasp/internal/mcp/toolreg/api"
	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/prompts"
)

// Actions supplies each tool’s existing operation.
type Actions struct {
	LiveUpdate api.Handler
}

func Tools(actions Actions) []api.Tool {
	return []api.Tool{
		{Name: "live_update", Group: api.Live, Call: actions.LiveUpdate, WorkflowOnly: true, Metadata: declareLiveUpdate},
	}
}

func declareLiveUpdate(l lang.Tag) map[string]any {
	d := func(k prompts.Key) string { return prompts.Text(l, k, nil) }
	return map[string]any{

		"description": d(prompts.ToolSpecLiveUpdate),
		"inputSchema": map[string]any{
			"type": "object",
			"properties": map[string]any{
				"session_id": map[string]any{"type": "string", "description": d(prompts.ToolSpecLiveUpdateSessionID)},
				"state": map[string]any{"type": "string", "enum": []string{
					string(models.LiveStateRefining), string(models.LiveStateAccepting), string(models.LiveStateReady), string(models.LiveStateFailed),
					string(models.LiveStateAccepted), string(models.LiveStateDiscarded), string(models.LiveStateDone),
				}},
				"file":    map[string]any{"type": "string", "description": d(prompts.ToolSpecLiveUpdateFile)},
				"variant": map[string]any{"type": "integer", "description": d(prompts.ToolSpecLiveUpdateVariant)},
				"variants": map[string]any{
					"type":        "array",
					"description": d(prompts.ToolSpecLiveUpdateVariants),
					"items": map[string]any{
						"type": "object",
						"properties": map[string]any{
							"n":     map[string]any{"type": "integer", "description": d(prompts.ToolSpecLiveUpdateVariantsItemN)},
							"label": map[string]any{"type": "string", "description": d(prompts.ToolSpecLiveUpdateVariantsItemLabel)},
						},
						"required": []string{"n"},
					},
				},
				"error": map[string]any{"type": "string", "description": d(prompts.ToolSpecLiveUpdateError)},
			},
			"required": []string{"session_id", "state"},
		},
	}
}
