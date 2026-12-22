// Package tools binds the MCP actions and descriptions owned by the reference plugin.
package tools

import (
	"github.com/cocofhu/grasp/internal/lang"
	"github.com/cocofhu/grasp/internal/prompts"
	"github.com/cocofhu/grasp/plugins/mcp/api"
)

type Host interface {
	ReadReference(string, string, map[string]any) (string, bool)
}
type actions struct {
	ReadReference api.Handler
}

func Bind(host Host) []api.Tool {
	return declarations(actions{
		ReadReference: api.Bind(host.ReadReference),
	})
}

func declarations(actions actions) []api.Tool {
	return []api.Tool{
		{Name: "read_reference", OmitBody: "reference", Group: api.Conversation, Call: actions.ReadReference, Metadata: declareReadReference},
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
