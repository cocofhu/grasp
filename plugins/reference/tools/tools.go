// Package tools binds the MCP actions and descriptions owned by the reference plugin.
package tools

import (
	"context"
	"encoding/json"
	"errors"
	"strings"

	"github.com/cocofhu/grasp/kernel/i18n"
	toolapi "github.com/cocofhu/grasp/plugins/agent/api/tool"
	toolregistry "github.com/cocofhu/grasp/plugins/mcp/api"
	referencemsg "github.com/cocofhu/grasp/plugins/reference/messages"
)

type Host interface {
	RequireSession(sessionID, token string) error
}

type Inputs struct {
	Reader   toolregistry.ReferenceReader `cap:"reference.reader"`
	ReadHelp referencemsg.ReadHelp
}

func Bind(host Host, in Inputs) []toolapi.Tool {
	tool := toolapi.Tool{Name: "read_reference", OmitBody: "reference", Group: toolapi.Conversation}
	if in.Reader == nil {
		tool.Call = func(context.Context, toolapi.Invocation) (string, bool) {
			return "read_reference failed: " + i18n.Text(i18n.EN, referencemsg.ToolReferenceUnavailable, nil), true
		}
	} else {
		tool.Metadata = func(l i18n.Tag) map[string]any { return declareReadReference(l, in.ReadHelp) }
		tool.Call = readReference(host, in.Reader)
	}
	return []toolapi.Tool{tool}
}

func readReference(host Host, reader toolregistry.ReferenceReader) toolapi.Handler {
	return func(ctx context.Context, call toolapi.Invocation) (string, bool) {
		const failure = "read_reference failed: "
		ref, _ := call.Arguments["ref"].(string)
		if strings.TrimSpace(ref) == "" {
			return failure + "ref is required", true
		}
		req, err := toolregistry.ParseReferencePage(call.Arguments)
		if err != nil {
			return failure + i18n.Message(i18n.EN, err), true
		}
		if err := host.RequireSession(call.SessionID, call.Token); err != nil {
			return failure + i18n.Message(i18n.EN, err), true
		}
		page, err := reader.ReadAttached(ctx, call.SessionID, ref, req)
		if err != nil {
			var hint *toolregistry.ReferenceHintError
			if errors.As(err, &hint) {
				return hint.Hint, false
			}
			return failure + i18n.Message(i18n.EN, err), true
		}
		data, err := json.Marshal(page)
		if err != nil {
			return failure + i18n.Message(i18n.EN, err), true
		}
		return string(data), false
	}
}

func declareReadReference(l i18n.Tag, help referencemsg.ReadHelp) map[string]any {
	return map[string]any{
		"description": help.Description(l),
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
