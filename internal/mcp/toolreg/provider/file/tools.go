// Package file binds the file MCP tools.
package file

import (
	"github.com/cocofhu/grasp/internal/lang"
	"github.com/cocofhu/grasp/internal/mcp/toolreg/api"
	"github.com/cocofhu/grasp/internal/prompts"
)

// Actions supplies each tool’s existing operation.
type Actions struct {
	SendFile           api.Handler
	UploadFileArtifact api.Handler
	SendArtifact       api.Handler
}

func Tools(actions Actions) []api.Tool {
	return []api.Tool{
		{Name: "send_file", Group: api.Files, Call: actions.SendFile, Metadata: declareSendFile},
		{Name: "upload_file_artifact", Group: api.Files, Call: actions.UploadFileArtifact, Metadata: declareUploadFileArtifact},
		{Name: "send_artifact", Group: api.Files, Call: actions.SendArtifact, Metadata: declareSendArtifact},
	}
}

func declareSendFile(l lang.Tag) map[string]any {
	d := func(k prompts.Key) string { return prompts.Text(l, k, nil) }
	return description(d(prompts.ToolSpecSendFile), map[string]any{"path": api.StringProperty(d(prompts.ToolSpecSendFilePath)), "name": api.StringProperty(d(prompts.ToolSpecSendFileName)), "caption": api.StringProperty(d(prompts.ToolSpecSendFileCaption))}, "path")
}

func declareUploadFileArtifact(l lang.Tag) map[string]any {
	d := func(k prompts.Key) string { return prompts.Text(l, k, nil) }
	return description(d(prompts.ToolSpecUploadFileArtifact), map[string]any{"path": api.StringProperty(d(prompts.ToolSpecUploadFileArtifactPath)), "name": api.StringProperty(d(prompts.ToolSpecUploadFileArtifactName))}, "path")
}

func declareSendArtifact(l lang.Tag) map[string]any {
	d := func(k prompts.Key) string { return prompts.Text(l, k, nil) }
	return description(d(prompts.ToolSpecSendArtifact), map[string]any{"artifact_id": api.StringProperty(d(prompts.ToolSpecSendArtifactArtifactID)), "revision": map[string]any{"type": "integer", "minimum": 1, "description": d(prompts.ToolSpecSendArtifactRevision)}, "caption": api.StringProperty(d(prompts.ToolSpecSendArtifactCaption))}, "artifact_id")
}

func description(desc string, props map[string]any, required ...string) map[string]any {
	return map[string]any{"description": desc, "inputSchema": map[string]any{"type": "object", "properties": props, "required": required, "additionalProperties": false}}
}
