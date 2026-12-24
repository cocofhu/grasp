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
	McpArtifactKindImageForbidden             = catalog.Key("mcp.artifact_kind_image_forbidden")
	McpArtifactNameEmpty                      = catalog.Key("mcp.artifact_name_empty")
	McpArtifactPreviewMissing                 = catalog.Key("mcp.artifact_preview_missing")
	McpArtifactPreviewOk                      = catalog.Key("mcp.artifact_preview_ok")
	McpArtifactPreviewConversationUnavailable = catalog.Key("mcp.artifact_preview_conversation_unavailable")
	McpImageUploadEmpty                       = catalog.Key("mcp.image_upload_empty")
	McpImageUploadNotBase64                   = catalog.Key("mcp.image_upload_not_base64")
	McpImageUploadNotImage                    = catalog.Key("mcp.image_upload_not_image")
	ToolSpecListArtifacts                     = catalog.Key("tool_spec.list_artifacts")
	ToolSpecReadArtifact                      = catalog.Key("tool_spec.read_artifact")
	ToolSpecReadArtifactName                  = catalog.Key("tool_spec.read_artifact_name")
	ToolSpecSendArtifact                      = catalog.Key("tool_spec.send_artifact")
	ToolSpecSendArtifactArtifactID            = catalog.Key("tool_spec.send_artifact_artifact_id")
	ToolSpecSendArtifactCaption               = catalog.Key("tool_spec.send_artifact_caption")
	ToolSpecSendArtifactRevision              = catalog.Key("tool_spec.send_artifact_revision")
	ToolSpecSendFile                          = catalog.Key("tool_spec.send_file")
	ToolSpecSendFileCaption                   = catalog.Key("tool_spec.send_file_caption")
	ToolSpecSendFileName                      = catalog.Key("tool_spec.send_file_name")
	ToolSpecSendFilePath                      = catalog.Key("tool_spec.send_file_path")
	ToolSpecSetArtifactPreview                = catalog.Key("tool_spec.set_artifact_preview")
	ToolSpecSetArtifactPreviewName            = catalog.Key("tool_spec.set_artifact_preview_name")
	ToolSpecUploadFileArtifact                = catalog.Key("tool_spec.upload_file_artifact")
	ToolSpecUploadFileArtifactName            = catalog.Key("tool_spec.upload_file_artifact_name")
	ToolSpecUploadFileArtifactPath            = catalog.Key("tool_spec.upload_file_artifact_path")
	ToolSpecWriteArtifact                     = catalog.Key("tool_spec.write_artifact")
	ToolSpecWriteArtifactContent              = catalog.Key("tool_spec.write_artifact_content")
	ToolSpecWriteArtifactKind                 = catalog.Key("tool_spec.write_artifact_kind")
	ToolSpecWriteArtifactName                 = catalog.Key("tool_spec.write_artifact_name")
)
