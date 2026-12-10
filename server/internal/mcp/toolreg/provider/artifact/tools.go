// Package artifact binds the artifact MCP tools.
package artifact

import (
	"github.com/cocofhu/grasp/internal/lang"
	"github.com/cocofhu/grasp/internal/mcp/toolreg/api"
	"github.com/cocofhu/grasp/internal/prompts"
)

// Actions supplies each tool’s existing operation.
type Actions struct {
	WriteArtifact       api.Handler
	ReadArtifact        api.Handler
	ListArtifacts       api.Handler
	UploadImageArtifact api.Handler
}

func Tools(actions Actions) []api.Tool {
	return []api.Tool{
		{Name: "write_artifact", Group: api.Base, Call: actions.WriteArtifact, Metadata: declareWriteArtifact},
		{Name: "read_artifact", Group: api.Base, Call: actions.ReadArtifact, Metadata: declareReadArtifact},
		{Name: "list_artifacts", Group: api.Base, Call: actions.ListArtifacts, Metadata: declareListArtifacts},
		{Name: "upload_image_artifact", Group: api.Base, Call: actions.UploadImageArtifact},
	}
}

func declareWriteArtifact(l lang.Tag) map[string]any {
	d := func(k prompts.Key) string { return prompts.Text(l, k, nil) }
	return map[string]any{

		"description": d(prompts.ToolSpecWriteArtifact),
		"inputSchema": map[string]any{
			"type": "object",
			"properties": map[string]any{
				"name":    api.StringProperty(d(prompts.ToolSpecWriteArtifactName)),
				"content": api.StringProperty(d(prompts.ToolSpecWriteArtifactContent)),
				"kind":    api.StringProperty(d(prompts.ToolSpecWriteArtifactKind)),
			},
			"required": []string{"name", "content"},
		},
	}
}

func declareReadArtifact(l lang.Tag) map[string]any {
	d := func(k prompts.Key) string { return prompts.Text(l, k, nil) }
	return map[string]any{

		"description": d(prompts.ToolSpecReadArtifact),
		"inputSchema": map[string]any{
			"type":       "object",
			"properties": map[string]any{"name": api.StringProperty(d(prompts.ToolSpecReadArtifactName))},
			"required":   []string{"name"},
		},
	}
}

func declareListArtifacts(l lang.Tag) map[string]any {
	d := func(k prompts.Key) string { return prompts.Text(l, k, nil) }
	return map[string]any{

		"description": d(prompts.ToolSpecListArtifacts),
		"inputSchema": map[string]any{"type": "object", "properties": map[string]any{}},
	}
}
