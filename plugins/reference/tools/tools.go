// Package tools binds the MCP actions and descriptions owned by the reference plugin.
package tools

import (
	"context"
	"strings"

	"github.com/cocofhu/grasp/kernel/i18n"
	toolapi "github.com/cocofhu/grasp/plugins/agent/api/tool"
	"github.com/cocofhu/grasp/plugins/reference/api"
	referencemsg "github.com/cocofhu/grasp/plugins/reference/messages"
)

type Host interface {
	ReadReference(context.Context, toolapi.Invocation) (string, bool)
}
type Inputs struct{ ReadHelp api.ReadHelp }

type actions struct {
	Help          api.ReadHelp
	ReadReference toolapi.Handler
}

func Bind(host Host, in Inputs) []toolapi.Tool {
	return declarations(actions{
		ReadReference: host.ReadReference, Help: in.ReadHelp,
	})
}

func declarations(actions actions) []toolapi.Tool {
	return []toolapi.Tool{
		{Name: "read_reference", OmitBody: "reference", Group: toolapi.Conversation, Call: actions.ReadReference, Metadata: func(l i18n.Tag) map[string]any { return declareReadReference(l, actions.Help) }},
	}
}
func declareReadReference(l i18n.Tag, help api.ReadHelp) map[string]any {
	notes := []string{i18n.Text(l, referencemsg.ToolReadReferenceDescription, nil)}
	for _, key := range help.Notes {
		notes = append(notes, i18n.Text(l, key, nil))
	}
	return map[string]any{

		"description": strings.Join(notes, " "),
		"annotations": map[string]any{"readOnlyHint": true, "destructiveHint": false, "idempotentHint": true, "openWorldHint": false},
		"inputSchema": map[string]any{
			"type": "object", "additionalProperties": false, "required": []string{"ref"},
			"properties": map[string]any{
				"ref":    map[string]any{"type": "string", "description": i18n.Text(l, referencemsg.ToolReadReferenceRef, nil)},
				"view":   map[string]any{"type": "string", "enum": []string{"summary", "messages"}, "default": "summary"},
				"cursor": map[string]any{"type": "string", "description": i18n.Text(l, referencemsg.ToolReadReferenceCursor, nil)},
				"limit":  map[string]any{"type": "integer", "minimum": 1, "maximum": 50, "default": 20},
			},
		},
	}
}
