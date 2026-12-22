// Package history binds the history MCP tools.
package history

import (
	"github.com/cocofhu/grasp/internal/lang"
	"github.com/cocofhu/grasp/internal/mcp/toolreg/api"
	"github.com/cocofhu/grasp/internal/prompts"
)

// Actions supplies each tool’s existing operation.
type Actions struct {
	GetHistory    api.Handler
	ReadReference api.Handler
}

func Tools(actions Actions) []api.Tool {
	return []api.Tool{
		{Name: "get_history", Group: api.Conversation, Call: actions.GetHistory, Metadata: declareGetHistory},
		{Name: "read_reference", Group: api.Conversation, Call: actions.ReadReference, Metadata: declareReadReference},
	}
}

func declareGetHistory(l lang.Tag) map[string]any {
	return map[string]any{

		"description": prompts.Text(l, prompts.ToolGetHistoryDescription, nil),
		"annotations": map[string]any{"readOnlyHint": true, "destructiveHint": false, "idempotentHint": true, "openWorldHint": false},
		"inputSchema": map[string]any{
			"type": "object", "additionalProperties": false,
			"properties": map[string]any{
				"view":   map[string]any{"type": "string", "enum": []string{"summary", "messages"}, "default": "summary"},
				"cursor": map[string]any{"type": "string", "description": prompts.Text(l, prompts.ToolGetHistoryCursor, nil)},
				"limit":  map[string]any{"type": "integer", "minimum": 1, "maximum": 50, "default": 20},
			},
		},
	}
}

func declareReadReference(l lang.Tag) map[string]any {
	return map[string]any{

		"description": prompts.Text(l, prompts.ToolReadReferenceDescription, nil),
		"annotations": map[string]any{"readOnlyHint": true, "destructiveHint": false, "idempotentHint": true, "openWorldHint": false},
		"inputSchema": map[string]any{
			"type": "object", "additionalProperties": false, "required": []string{"ref"},
			"properties": map[string]any{
				"ref":    map[string]any{"type": "string", "description": prompts.Text(l, prompts.ToolReadReferenceRef, nil)},
				"view":   map[string]any{"type": "string", "enum": []string{"summary", "messages"}, "default": "summary"},
				"cursor": map[string]any{"type": "string", "description": prompts.Text(l, prompts.ToolReadReferenceCursor, nil)},
				"limit":  map[string]any{"type": "integer", "minimum": 1, "maximum": 50, "default": 20},
			},
		},
	}
}
