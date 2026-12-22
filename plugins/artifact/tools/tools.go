// Package tools binds the MCP actions and descriptions owned by the artifact plugin.
package tools

import (
	"github.com/cocofhu/grasp/internal/lang"
	"github.com/cocofhu/grasp/internal/prompts"
	"github.com/cocofhu/grasp/plugins/mcp/api"
)

type Host interface {
	ToolSetArtifactPreview(string, string, map[string]any) (string, bool)
	ToolListArtifacts(string, string, map[string]any) (string, bool)
	ToolReadArtifact(string, string, map[string]any) (string, bool)
	ToolWriteArtifact(string, string, map[string]any) (string, bool)
	RunFileTool(string, string, string, map[string]any) (string, bool)
	ToolUploadImageArtifact(string, string, map[string]any) (string, bool)
}
type actions struct {
	SetArtifactPreview  api.Handler
	ListArtifacts       api.Handler
	ReadArtifact        api.Handler
	WriteArtifact       api.Handler
	SendArtifact        api.Handler
	UploadFileArtifact  api.Handler
	UploadImageArtifact api.Handler
	SendFile            api.Handler
}

func Bind(host Host) []api.Tool {
	return declarations(actions{
		SetArtifactPreview:  api.Bind(host.ToolSetArtifactPreview),
		ListArtifacts:       api.Bind(host.ToolListArtifacts),
		ReadArtifact:        api.Bind(host.ToolReadArtifact),
		WriteArtifact:       api.Bind(host.ToolWriteArtifact),
		SendArtifact:        api.BindNamed(host.RunFileTool, "send_artifact"),
		UploadFileArtifact:  api.BindNamed(host.RunFileTool, "upload_file_artifact"),
		UploadImageArtifact: api.Bind(host.ToolUploadImageArtifact),
		SendFile:            api.BindNamed(host.RunFileTool, "send_file"),
	})
}

func declarations(actions actions) []api.Tool {
	return []api.Tool{
		{Name: "set_artifact_preview", Group: api.Base, Call: actions.SetArtifactPreview, Metadata: declareSetArtifactPreview},
		{Name: "list_artifacts", Group: api.Base, Call: actions.ListArtifacts, Metadata: declareListArtifacts},
		{Name: "read_artifact", OmitBody: "artifact", Group: api.Base, Call: actions.ReadArtifact, Metadata: declareReadArtifact},
		{Name: "write_artifact", Group: api.Base, Call: actions.WriteArtifact, Metadata: declareWriteArtifact},
		{Name: "send_artifact", Group: api.Files, Call: actions.SendArtifact, Metadata: declareSendArtifact},
		{Name: "upload_file_artifact", Group: api.Files, Call: actions.UploadFileArtifact, Metadata: declareUploadFileArtifact},
		{Name: "upload_image_artifact", Group: api.Base, Call: actions.UploadImageArtifact},
		{Name: "send_file", Group: api.Files, Call: actions.SendFile, Metadata: declareSendFile},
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

func declareListArtifacts(l lang.Tag) map[string]any {
	d := func(k prompts.Key) string { return prompts.Text(l, k, nil) }
	return map[string]any{

		"description": d(prompts.ToolSpecListArtifacts),
		"inputSchema": map[string]any{"type": "object", "properties": map[string]any{}},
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

func declareSendArtifact(l lang.Tag) map[string]any {
	d := func(k prompts.Key) string { return prompts.Text(l, k, nil) }
	return description(d(prompts.ToolSpecSendArtifact), map[string]any{"artifact_id": api.StringProperty(d(prompts.ToolSpecSendArtifactArtifactID)), "revision": map[string]any{"type": "integer", "minimum": 1, "description": d(prompts.ToolSpecSendArtifactRevision)}, "caption": api.StringProperty(d(prompts.ToolSpecSendArtifactCaption))}, "artifact_id")
}

func declareUploadFileArtifact(l lang.Tag) map[string]any {
	d := func(k prompts.Key) string { return prompts.Text(l, k, nil) }
	return description(d(prompts.ToolSpecUploadFileArtifact), map[string]any{"path": api.StringProperty(d(prompts.ToolSpecUploadFileArtifactPath)), "name": api.StringProperty(d(prompts.ToolSpecUploadFileArtifactName))}, "path")
}

func declareSendFile(l lang.Tag) map[string]any {
	d := func(k prompts.Key) string { return prompts.Text(l, k, nil) }
	return description(d(prompts.ToolSpecSendFile), map[string]any{"path": api.StringProperty(d(prompts.ToolSpecSendFilePath)), "name": api.StringProperty(d(prompts.ToolSpecSendFileName)), "caption": api.StringProperty(d(prompts.ToolSpecSendFileCaption))}, "path")
}

func description(desc string, props map[string]any, required ...string) map[string]any {
	return map[string]any{"description": desc, "inputSchema": map[string]any{"type": "object", "properties": props, "required": required, "additionalProperties": false}}
}
