// Package tools binds the MCP actions and descriptions owned by the reference plugin.
package tools

import (
	"github.com/cocofhu/grasp/internal/lang"
	"github.com/cocofhu/grasp/internal/prompts"
	toolapi "github.com/cocofhu/grasp/plugins/agent/api/tool"
	referencemsg "github.com/cocofhu/grasp/plugins/reference/messages"
)

type Host interface {
	ReadReference(string, string, map[string]any) (string, bool)
}
type actions struct {
	ReadReference toolapi.Handler
}

func Bind(host Host) []toolapi.Tool {
	return declarations(actions{
		ReadReference: toolapi.Bind(host.ReadReference),
	})
}

func declarations(actions actions) []toolapi.Tool {
	return []toolapi.Tool{
		{Name: "read_reference", OmitBody: "reference", Group: toolapi.Conversation, Call: actions.ReadReference, Metadata: declareReadReference},
	}
}
func declareReadReference(l lang.Tag) map[string]any {
	return map[string]any{

		"description": prompts.Text(l, referencemsg.ToolReadReferenceDescription, nil),
		"annotations": map[string]any{"readOnlyHint": true, "destructiveHint": false, "idempotentHint": true, "openWorldHint": false},
		"inputSchema": map[string]any{
			"type": "object", "additionalProperties": false, "required": []string{"ref"},
			"properties": map[string]any{
				"ref":    map[string]any{"type": "string", "description": prompts.Text(l, referencemsg.ToolReadReferenceRef, nil)},
				"view":   map[string]any{"type": "string", "enum": []string{"summary", "messages"}, "default": "summary"},
				"cursor": map[string]any{"type": "string", "description": prompts.Text(l, referencemsg.ToolReadReferenceCursor, nil)},
				"limit":  map[string]any{"type": "integer", "minimum": 1, "maximum": 50, "default": 20},
			},
		},
	}
}
