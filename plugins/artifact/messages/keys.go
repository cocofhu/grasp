// Package messages owns the artifact plugin translations.
package messages

import (
	"embed"

	"github.com/cocofhu/grasp/kernel/i18n"
)

//go:embed locales
var files embed.FS

var catalog = i18n.MustLoad(files)

var (
	ToolSpecShareArtifact             = catalog.Key("tool_spec.share_artifact")
	ToolSpecShareTarget               = catalog.Key("tool_spec.share_target")
	ToolSpecShareRevoke               = catalog.Key("tool_spec.share_revoke")
	ToolSpecRegisterArtifactOperation = catalog.Key("tool_spec.register_artifact_operation")
	ToolSpecRegisterArtifactName      = catalog.Key("tool_spec.register_artifact_name")
	ToolSpecRegisterArtifactPath      = catalog.Key("tool_spec.register_artifact_path")
	ToolSpecRegisterArtifact          = catalog.Key("tool_spec.register_artifact")
	ToolSpecListArtifacts             = catalog.Key("tool_spec.list_artifacts")
	ToolSpecGetArtifact               = catalog.Key("tool_spec.get_artifact")
	ToolSpecGetArtifactRef            = catalog.Key("tool_spec.get_artifact_ref")
	ToolSpecGetArtifactRevision       = catalog.Key("tool_spec.get_artifact_revision")
	ToolSpecSendArtifact              = catalog.Key("tool_spec.send_artifact")
	ToolSpecArtifactID                = catalog.Key("tool_spec.artifact_id")
	ToolSpecSendArtifactCaption       = catalog.Key("tool_spec.send_artifact_caption")
	ToolSpecSendArtifactRevision      = catalog.Key("tool_spec.send_artifact_revision")
	ToolSpecSendFile                  = catalog.Key("tool_spec.send_file")
	ToolSpecSendFileCaption           = catalog.Key("tool_spec.send_file_caption")
	ToolSpecSendFileName              = catalog.Key("tool_spec.send_file_name")
	ToolSpecSendFilePath              = catalog.Key("tool_spec.send_file_path")
	ToolSpecPinArtifact               = catalog.Key("tool_spec.pin_artifact")
	ToolSpecPinArtifactRevision       = catalog.Key("tool_spec.pin_artifact_revision")
)
