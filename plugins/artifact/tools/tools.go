// Package tools binds the MCP actions and descriptions owned by the artifact plugin.
package tools

import (
	"github.com/cocofhu/grasp/kernel/i18n"
	toolapi "github.com/cocofhu/grasp/plugins/agent/api/tool"
	artifactmsg "github.com/cocofhu/grasp/plugins/artifact/messages"
	toolregistry "github.com/cocofhu/grasp/plugins/mcp/api"
)

type Inputs struct {
	References toolregistry.ArtifactReferences `cap:"reference.reader" optional:"true"`
	Store      toolregistry.ArtifactStore      `cap:"artifact.service"`
	Files      toolregistry.ArtifactFiles      `cap:"artifact.delivery"`
}

type actions struct {
	ShareArtifact    toolapi.Handler
	PinArtifact      toolapi.Handler
	ListArtifacts    toolapi.Handler
	GetArtifact      toolapi.Handler
	RegisterArtifact toolapi.Handler
	SendArtifact     toolapi.Handler
}

func Bind(a Inputs) []toolapi.Tool {
	tools := declarations(actions{
		PinArtifact:      a.pinArtifact,
		ShareArtifact:    a.shareArtifact,
		ListArtifacts:    a.listArtifacts,
		GetArtifact:      a.getArtifact,
		RegisterArtifact: a.registerArtifact,
		SendArtifact:     a.sendArtifact,
	})
	for i := range tools {
		if tools[i].Group != toolapi.Files {
			continue
		}
		if a.Files == nil {
			tools[i].Metadata = nil
		} else {
			declare := tools[i].Metadata
			tools[i].Metadata = func(l i18n.Tag) map[string]any {
				spec := declare(l)
				spec["x-grasp-max-bytes"] = a.Files.MaxFileBytes()
				return spec
			}
		}
	}
	return tools
}

func declarations(actions actions) []toolapi.Tool {
	return []toolapi.Tool{
		{Name: "pin_artifact", Group: toolapi.Base, Call: actions.PinArtifact, Metadata: declarePinArtifact},
		{Name: "list_artifacts", Group: toolapi.Base, Call: actions.ListArtifacts, Metadata: declareListArtifacts},
		{Name: "get_artifact", OmitBody: "artifact", Group: toolapi.Base, Call: actions.GetArtifact, Metadata: declareGetArtifact},
		{Name: "share_artifact", Group: toolapi.Base, Call: actions.ShareArtifact, Metadata: declareShareArtifact},
		{Name: "register_artifact", Group: toolapi.Files, Call: actions.RegisterArtifact, Metadata: declareRegisterArtifact},
		{Name: "send_artifact", Group: toolapi.Files, Call: actions.SendArtifact, Metadata: declareSendArtifact},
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
	return description(i18n.Text(l, artifactmsg.ToolSpecListArtifacts, nil), map[string]any{
		searchProperty: map[string]any{"type": "string"},
		sourceProperty: map[string]any{"type": "string", "enum": []string{"local", "shared", "referenced"}},
		cursorProperty: map[string]any{"type": "string"},
		limitProperty:  map[string]any{"type": "integer", "minimum": 1, "maximum": 100, "default": 24},
	})
}

func declareGetArtifact(l i18n.Tag) map[string]any {
	d := func(k i18n.Key) string { return i18n.Text(l, k, nil) }
	return map[string]any{
		"description": d(artifactmsg.ToolSpecGetArtifact),
		"inputSchema": map[string]any{
			"type": "object", "additionalProperties": false,
			"properties": map[string]any{
				artifactIDProperty: toolapi.StringProperty(d(artifactmsg.ToolSpecArtifactID)),
				revisionProperty:   map[string]any{"type": "integer", "minimum": 1, "description": d(artifactmsg.ToolSpecGetArtifactRevision)},
				"ref":              toolapi.StringProperty(d(artifactmsg.ToolSpecGetArtifactRef)),
			},
			"oneOf": []map[string]any{
				{"required": []string{artifactIDProperty, revisionProperty}, "maxProperties": 2},
				{"required": []string{"ref"}, "maxProperties": 1},
			},
		},
	}
}

func declareShareArtifact(l i18n.Tag) map[string]any {
	d := func(k i18n.Key) string { return i18n.Text(l, k, nil) }
	return description(d(artifactmsg.ToolSpecShareArtifact), map[string]any{
		artifactIDProperty: toolapi.StringProperty(d(artifactmsg.ToolSpecArtifactID)),
		revisionProperty:   map[string]any{"type": "integer", "minimum": 1},
		targetProperty:     toolapi.StringProperty(d(artifactmsg.ToolSpecShareTarget)),
		revokeProperty:     map[string]any{"type": "boolean", "description": d(artifactmsg.ToolSpecShareRevoke)},
	}, artifactIDProperty, revisionProperty, targetProperty)
}

func declareRegisterArtifact(l i18n.Tag) map[string]any {
	d := func(k i18n.Key) string { return i18n.Text(l, k, nil) }
	return description(d(artifactmsg.ToolSpecRegisterArtifact), map[string]any{
		"path":         toolapi.StringProperty(d(artifactmsg.ToolSpecRegisterArtifactPath)),
		"name":         toolapi.StringProperty(d(artifactmsg.ToolSpecRegisterArtifactName)),
		"operation_id": toolapi.StringProperty(d(artifactmsg.ToolSpecRegisterArtifactOperation)),
	}, "path", "operation_id")
}

func declareSendArtifact(l i18n.Tag) map[string]any {
	d := func(k i18n.Key) string { return i18n.Text(l, k, nil) }
	spec := description(d(artifactmsg.ToolSpecSendArtifact), map[string]any{
		pathProperty:       toolapi.StringProperty(d(artifactmsg.ToolSpecRegisterArtifactPath)),
		nameProperty:       toolapi.StringProperty(d(artifactmsg.ToolSpecRegisterArtifactName)),
		artifactIDProperty: toolapi.StringProperty(d(artifactmsg.ToolSpecArtifactID)),
		revisionProperty:   map[string]any{"type": "integer", "minimum": 1, "description": d(artifactmsg.ToolSpecSendArtifactRevision)},
		operationProperty:  toolapi.StringProperty(d(artifactmsg.ToolSpecSendArtifactOperation)),
		captionProperty:    toolapi.StringProperty(d(artifactmsg.ToolSpecSendArtifactCaption)),
	}, operationProperty)
	spec["inputSchema"].(map[string]any)["oneOf"] = []map[string]any{
		{"required": []string{pathProperty}, "not": map[string]any{"anyOf": []map[string]any{
			{"required": []string{artifactIDProperty}}, {"required": []string{revisionProperty}},
		}}},
		{"required": []string{artifactIDProperty, revisionProperty}, "not": map[string]any{"anyOf": []map[string]any{
			{"required": []string{pathProperty}}, {"required": []string{nameProperty}},
		}}},
	}
	return spec
}

func description(desc string, props map[string]any, required ...string) map[string]any {
	schema := map[string]any{"type": "object", "properties": props, "additionalProperties": false}
	if len(required) > 0 {
		schema["required"] = required
	}
	return map[string]any{"description": desc, "inputSchema": schema}
}
