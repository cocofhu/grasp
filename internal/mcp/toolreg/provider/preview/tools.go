// Package preview binds the preview MCP tools.
package preview

import (
	"github.com/cocofhu/grasp/internal/lang"
	"github.com/cocofhu/grasp/internal/mcp/toolreg/api"
	"github.com/cocofhu/grasp/internal/prompts"
)

// Actions supplies each tool’s existing operation.
type Actions struct {
	SetPreview         api.Handler
	SetArtifactPreview api.Handler
}

func Tools(actions Actions) []api.Tool {
	return []api.Tool{
		{Name: "set_preview", Group: api.Base, Call: actions.SetPreview, Metadata: declareSetPreview},
		{Name: "set_artifact_preview", Group: api.Base, Call: actions.SetArtifactPreview, Metadata: declareSetArtifactPreview},
	}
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

func declareSetArtifactPreview(l lang.Tag) map[string]any {
	d := func(k prompts.Key) string { return prompts.Text(l, k, nil) }
	return map[string]any{

		"description": d(prompts.ToolSpecSetArtifactPreview),
		"inputSchema": map[string]any{
			"type": "object",
			"properties": map[string]any{
				"name": api.StringProperty(d(prompts.ToolSpecSetArtifactPreviewName)),
			},
			"required": []string{"name"},
		},
	}
}
