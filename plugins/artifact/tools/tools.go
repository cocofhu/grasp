// Package tools binds the MCP actions and descriptions owned by the artifact plugin.
package tools

import (
	"github.com/cocofhu/grasp/kernel/i18n"
	toolapi "github.com/cocofhu/grasp/plugins/agent/api/tool"
	artifactmsg "github.com/cocofhu/grasp/plugins/artifact/messages"
	toolregistry "github.com/cocofhu/grasp/plugins/mcp/api"
)

type Inputs struct {
	Store toolregistry.ArtifactStore `cap:"artifact.service"`
	Files toolregistry.ArtifactFiles `cap:"artifact.delivery"`
}

type actions struct {
	PinArtifact         toolapi.Handler
	ListArtifacts       toolapi.Handler
	ReadArtifact        toolapi.Handler
	WriteArtifact       toolapi.Handler
	SendArtifact        toolapi.Handler
	UploadFileArtifact  toolapi.Handler
	UploadImageArtifact toolapi.Handler
	SendFile            toolapi.Handler
}

func Bind(a Inputs) []toolapi.Tool {
	tools := declarations(actions{
		PinArtifact:         a.pinArtifact,
		ListArtifacts:       a.listArtifacts,
		ReadArtifact:        a.readArtifact,
		WriteArtifact:       a.writeArtifact,
		SendArtifact:        a.fileTool("send_artifact"),
		UploadFileArtifact:  a.fileTool("upload_file_artifact"),
		UploadImageArtifact: a.uploadImageArtifact,
		SendFile:            a.fileTool("send_file"),
	})
	if a.Files == nil {
		for i := range tools {
			if tools[i].Group == toolapi.Files {
				tools[i].Metadata = nil
			}
		}
	}
	return tools
}

func declarations(actions actions) []toolapi.Tool {
	return []toolapi.Tool{
		{Name: "pin_artifact", Group: toolapi.Base, Call: actions.PinArtifact, Metadata: declarePinArtifact},
		{Name: "list_artifacts", Group: toolapi.Base, Call: actions.ListArtifacts, Metadata: declareListArtifacts},
		{Name: "read_artifact", OmitBody: "artifact", Group: toolapi.Base, Call: actions.ReadArtifact, Metadata: declareReadArtifact},
		{Name: "write_artifact", Group: toolapi.Base, Call: actions.WriteArtifact, Metadata: declareWriteArtifact},
		{Name: "send_artifact", Group: toolapi.Files, Call: actions.SendArtifact, Metadata: declareSendArtifact},
		{Name: "upload_file_artifact", Group: toolapi.Files, Call: actions.UploadFileArtifact, Metadata: declareUploadFileArtifact},
		{Name: "upload_image_artifact", Group: toolapi.Base, Call: actions.UploadImageArtifact},
		{Name: "send_file", Group: toolapi.Files, Call: actions.SendFile, Metadata: declareSendFile},
	}
}

func declarePinArtifact(l i18n.Tag) map[string]any {
	d := func(k i18n.Key) string { return i18n.Text(l, k, nil) }
	return description(d(artifactmsg.ToolSpecPinArtifact), map[string]any{
		artifactIDProperty: toolapi.StringProperty(d(artifactmsg.ToolSpecArtifactID)),
		revisionProperty:   map[string]any{"type": "integer", "minimum": 1, "description": d(artifactmsg.ToolSpecPinArtifactRevision)},
	}, artifactIDProperty)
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
	return description(d(artifactmsg.ToolSpecSendArtifact), map[string]any{"artifact_id": toolapi.StringProperty(d(artifactmsg.ToolSpecArtifactID)), "revision": map[string]any{"type": "integer", "minimum": 1, "description": d(artifactmsg.ToolSpecSendArtifactRevision)}, "caption": toolapi.StringProperty(d(artifactmsg.ToolSpecSendArtifactCaption))}, "artifact_id")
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
