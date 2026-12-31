// Package tools contributes a turn-bound diagram editor to the MCP host.
package tools

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"

	apperr "github.com/cocofhu/grasp/kernel/errors"
	"github.com/cocofhu/grasp/kernel/i18n"
	toolapi "github.com/cocofhu/grasp/plugins/agent/api/tool"
	"github.com/cocofhu/grasp/plugins/excalidraw/api"
	"github.com/cocofhu/grasp/plugins/excalidraw/messages"
)

const name = "save_excalidraw"

type Inputs struct {
	Editor api.Editor
}

func Bind(in Inputs) []toolapi.Tool {
	return []toolapi.Tool{{Name: name, Group: toolapi.Base, Metadata: describe, Call: in.save}}
}

func describe(l i18n.Tag) map[string]any {
	return map[string]any{
		"description": i18n.Text(l, messages.Save, nil),
		"inputSchema": map[string]any{
			"type": "object", "additionalProperties": false,
			"properties": map[string]any{
				"name":          map[string]any{"type": "string"},
				"artifact_id":   map[string]any{"type": "string"},
				"base_revision": map[string]any{"type": "integer", "minimum": 0},
				"scene":         map[string]any{"type": "object"},
			},
			"required": []string{"name", "base_revision", "scene"},
		},
	}
}

func (in Inputs) save(ctx context.Context, call toolapi.Invocation) (string, bool) {
	if call.Restricted || call.SessionID == "" || call.Token == "" || call.HasTool == nil || !call.HasTool(name) {
		return "save_excalidraw: permission denied", true
	}
	var doc api.Document
	raw, err := json.Marshal(call.Arguments)
	if err != nil || json.Unmarshal(raw, &doc) != nil {
		return "save_excalidraw: invalid input", true
	}
	result, err := in.Editor.SaveTurn(ctx, call.SessionID, doc)
	if err != nil {
		var failure *apperr.Error
		if errors.As(err, &failure) && failure.Status == http.StatusConflict {
			return "artifact_revision_conflict: read the latest diagram and merge changes", true
		}
		return "save_excalidraw: write rejected", true
	}
	data, _ := json.Marshal(result)
	return string(data), false
}
