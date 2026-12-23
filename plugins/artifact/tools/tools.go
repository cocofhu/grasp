// Package tools binds the MCP actions and descriptions owned by the artifact plugin.
package tools

import (
	"context"

	"github.com/cocofhu/grasp/kernel/i18n"
	toolapi "github.com/cocofhu/grasp/plugins/agent/api/tool"
	artifactmsg "github.com/cocofhu/grasp/plugins/artifact/messages"
)

type Host interface {
	ToolSetArtifactPreview(string, string, map[string]any) (string, bool)
	ArtifactListJSON(string, string) (string, error)
	ReadArtifact(string, string, string) (string, error)
	WriteArtifact(string, string, string, string, string) (string, error)
	ResolveArtifactKind(string, string) (string, error)
	RunFileTool(string, string, string, map[string]any) (string, bool)
	UploadImageArtifact(string, string, string, string) (string, error)
}
type actions struct {
	SetArtifactPreview  toolapi.Handler
	ListArtifacts       toolapi.Handler
	ReadArtifact        toolapi.Handler
	WriteArtifact       toolapi.Handler
	SendArtifact        toolapi.Handler
	UploadFileArtifact  toolapi.Handler
	UploadImageArtifact toolapi.Handler
	SendFile            toolapi.Handler
}

// Inputs uses the owner's writer, scoped by the verified MCP invocation.
type Inputs struct {
	Service interface {
		Save(context.Context, string, string, string, string) (string, error)
	} `cap:"artifact.service"`
}

func Bind(host Host, in Inputs) []toolapi.Tool {
	a := artifactActions{Host: host, Inputs: in}
	return declarations(actions{
		SetArtifactPreview:  toolapi.Bind(host.ToolSetArtifactPreview),
		ListArtifacts:       a.listArtifacts,
		ReadArtifact:        a.readArtifact,
		WriteArtifact:       a.writeArtifact,
		SendArtifact:        toolapi.BindNamed(host.RunFileTool, "send_artifact"),
		UploadFileArtifact:  toolapi.BindNamed(host.RunFileTool, "upload_file_artifact"),
		UploadImageArtifact: a.uploadImageArtifact,
		SendFile:            toolapi.BindNamed(host.RunFileTool, "send_file"),
	})
}

func declarations(actions actions) []toolapi.Tool {
	return []toolapi.Tool{
		{Name: "set_artifact_preview", Group: toolapi.Base, Call: actions.SetArtifactPreview, Metadata: declareSetArtifactPreview},
		{Name: "list_artifacts", Group: toolapi.Base, Call: actions.ListArtifacts, Metadata: declareListArtifacts},
		{Name: "read_artifact", OmitBody: "artifact", Group: toolapi.Base, Call: actions.ReadArtifact, Metadata: declareReadArtifact},
		{Name: "write_artifact", Group: toolapi.Base, Call: actions.WriteArtifact, Metadata: declareWriteArtifact},
		{Name: "send_artifact", Group: toolapi.Files, Call: actions.SendArtifact, Metadata: declareSendArtifact},
		{Name: "upload_file_artifact", Group: toolapi.Files, Call: actions.UploadFileArtifact, Metadata: declareUploadFileArtifact},
		{Name: "upload_image_artifact", Group: toolapi.Base, Call: actions.UploadImageArtifact},
		{Name: "send_file", Group: toolapi.Files, Call: actions.SendFile, Metadata: declareSendFile},
	}
}
func declareSetArtifactPreview(l i18n.Tag) map[string]any {
	d := func(k i18n.Key) string { return i18n.Text(l, k, nil) }
	return map[string]any{

		"description": d(artifactmsg.ToolSpecSetArtifactPreview),
		"inputSchema": map[string]any{
			"type": "object",
			"properties": map[string]any{
				"name": toolapi.StringProperty(d(artifactmsg.ToolSpecSetArtifactPreviewName)),
			},
			"required": []string{"name"},
		},
	}
}

func declareListArtifacts(l i18n.Tag) map[string]any {
	d := func(k i18n.Key) string { return i18n.Text(l, k, nil) }
	return map[string]any{

		"description": d(artifactmsg.ToolSpecListArtifacts),
		"inputSchema": map[string]any{"type": "object", "properties": map[string]any{}},
	}
}

func declareReadArtifact(l i18n.Tag) map[string]any {
	d := func(k i18n.Key) string { return i18n.Text(l, k, nil) }
	return map[string]any{

		"description": d(artifactmsg.ToolSpecReadArtifact),
		"inputSchema": map[string]any{
			"type":       "object",
			"properties": map[string]any{"name": toolapi.StringProperty(d(artifactmsg.ToolSpecReadArtifactName))},
			"required":   []string{"name"},
		},
	}
}

func declareWriteArtifact(l i18n.Tag) map[string]any {
	d := func(k i18n.Key) string { return i18n.Text(l, k, nil) }
	return map[string]any{

		"description": d(artifactmsg.ToolSpecWriteArtifact),
		"inputSchema": map[string]any{
			"type": "object",
			"properties": map[string]any{
				"name":    toolapi.StringProperty(d(artifactmsg.ToolSpecWriteArtifactName)),
				"content": toolapi.StringProperty(d(artifactmsg.ToolSpecWriteArtifactContent)),
				"kind":    toolapi.StringProperty(d(artifactmsg.ToolSpecWriteArtifactKind)),
			},
			"required": []string{"name", "content"},
		},
	}
}

func declareSendArtifact(l i18n.Tag) map[string]any {
	d := func(k i18n.Key) string { return i18n.Text(l, k, nil) }
	return description(d(artifactmsg.ToolSpecSendArtifact), map[string]any{"artifact_id": toolapi.StringProperty(d(artifactmsg.ToolSpecSendArtifactArtifactID)), "revision": map[string]any{"type": "integer", "minimum": 1, "description": d(artifactmsg.ToolSpecSendArtifactRevision)}, "caption": toolapi.StringProperty(d(artifactmsg.ToolSpecSendArtifactCaption))}, "artifact_id")
}

func declareUploadFileArtifact(l i18n.Tag) map[string]any {
	d := func(k i18n.Key) string { return i18n.Text(l, k, nil) }
	return description(d(artifactmsg.ToolSpecUploadFileArtifact), map[string]any{"path": toolapi.StringProperty(d(artifactmsg.ToolSpecUploadFileArtifactPath)), "name": toolapi.StringProperty(d(artifactmsg.ToolSpecUploadFileArtifactName))}, "path")
}

func declareSendFile(l i18n.Tag) map[string]any {
	d := func(k i18n.Key) string { return i18n.Text(l, k, nil) }
	return description(d(artifactmsg.ToolSpecSendFile), map[string]any{"path": toolapi.StringProperty(d(artifactmsg.ToolSpecSendFilePath)), "name": toolapi.StringProperty(d(artifactmsg.ToolSpecSendFileName)), "caption": toolapi.StringProperty(d(artifactmsg.ToolSpecSendFileCaption))}, "path")
}

func description(desc string, props map[string]any, required ...string) map[string]any {
	return map[string]any{"description": desc, "inputSchema": map[string]any{"type": "object", "properties": props, "required": required, "additionalProperties": false}}
}
