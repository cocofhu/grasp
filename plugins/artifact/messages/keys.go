// Package messages owns the artifact plugin translations.
package messages

import (
	"embed"

	"github.com/cocofhu/grasp/internal/prompts"
)

//go:embed locales
var files embed.FS

var catalog = prompts.MustLoad(files)

var (
	ToolSpecListArtifacts          = catalog.Key("tool_spec.list_artifacts")
	ToolSpecReadArtifact           = catalog.Key("tool_spec.read_artifact")
	ToolSpecReadArtifactName       = catalog.Key("tool_spec.read_artifact_name")
	ToolSpecSendArtifact           = catalog.Key("tool_spec.send_artifact")
	ToolSpecSendArtifactArtifactID = catalog.Key("tool_spec.send_artifact_artifact_id")
	ToolSpecSendArtifactCaption    = catalog.Key("tool_spec.send_artifact_caption")
	ToolSpecSendArtifactRevision   = catalog.Key("tool_spec.send_artifact_revision")
	ToolSpecSendFile               = catalog.Key("tool_spec.send_file")
	ToolSpecSendFileCaption        = catalog.Key("tool_spec.send_file_caption")
	ToolSpecSendFileName           = catalog.Key("tool_spec.send_file_name")
	ToolSpecSendFilePath           = catalog.Key("tool_spec.send_file_path")
	ToolSpecSetArtifactPreview     = catalog.Key("tool_spec.set_artifact_preview")
	ToolSpecSetArtifactPreviewName = catalog.Key("tool_spec.set_artifact_preview_name")
	ToolSpecUploadFileArtifact     = catalog.Key("tool_spec.upload_file_artifact")
	ToolSpecUploadFileArtifactName = catalog.Key("tool_spec.upload_file_artifact_name")
	ToolSpecUploadFileArtifactPath = catalog.Key("tool_spec.upload_file_artifact_path")
	ToolSpecWriteArtifact          = catalog.Key("tool_spec.write_artifact")
	ToolSpecWriteArtifactContent   = catalog.Key("tool_spec.write_artifact_content")
	ToolSpecWriteArtifactKind      = catalog.Key("tool_spec.write_artifact_kind")
	ToolSpecWriteArtifactName      = catalog.Key("tool_spec.write_artifact_name")
)
