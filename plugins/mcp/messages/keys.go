// Package messages owns the mcp plugin translations.
package messages

import (
	"embed"

	"github.com/cocofhu/grasp/internal/prompts"
)

//go:embed locales
var files embed.FS

var catalog = prompts.MustLoad(files)

var (
	HistoryUnavailable                        = catalog.Key("history.unavailable")
	McpArtifactKindImageForbidden             = catalog.Key("mcp.artifact_kind_image_forbidden")
	McpArtifactNameEmpty                      = catalog.Key("mcp.artifact_name_empty")
	McpArtifactPreviewMissing                 = catalog.Key("mcp.artifact_preview_missing")
	McpArtifactPreviewOk                      = catalog.Key("mcp.artifact_preview_ok")
	McpArtifactPreviewConversationUnavailable = catalog.Key("mcp.artifact_preview_conversation_unavailable")
	McpAskFormInvalid                         = catalog.Key("mcp.ask_form_invalid")
	McpAskFormOk                              = catalog.Key("mcp.ask_form_ok")
	McpAskQuestionInvalid                     = catalog.Key("mcp.ask_question_invalid")
	McpAskQuestionOk                          = catalog.Key("mcp.ask_question_ok")
	McpAskQuestionUnavailable                 = catalog.Key("mcp.ask_question_unavailable")
	McpCommandPlaceholder                     = catalog.Key("mcp.command_placeholder")
	McpImageUploadEmpty                       = catalog.Key("mcp.image_upload_empty")
	McpImageUploadNotBase64                   = catalog.Key("mcp.image_upload_not_base64")
	McpImageUploadNotImage                    = catalog.Key("mcp.image_upload_not_image")
	McpPreviewAttached                        = catalog.Key("mcp.preview_attached")
	McpPreviewBindDegraded                    = catalog.Key("mcp.preview_bind_degraded")
	McpPreviewDesktop                         = catalog.Key("mcp.preview_desktop")
	McpPreviewDetachUnknown                   = catalog.Key("mcp.preview_detach_unknown")
	McpPreviewRuntimeUnavailable              = catalog.Key("mcp.preview_runtime_unavailable")
	McpPreviewNoResponse                      = catalog.Key("mcp.preview_no_response")
	McpPreviewNotListening                    = catalog.Key("mcp.preview_not_listening")
	McpPreviewNotListeningShort               = catalog.Key("mcp.preview_not_listening_short")
	McpPreviewNote                            = catalog.Key("mcp.preview_note")
	McpPreviewOk                              = catalog.Key("mcp.preview_ok")
	McpPreviewPicked                          = catalog.Key("mcp.preview_picked")
	McpPreviewPortOrURL                       = catalog.Key("mcp.preview_port_or_url")
	McpPreviewProxyURL                        = catalog.Key("mcp.preview_proxy_url")
	McpPreviewPublicURL                       = catalog.Key("mcp.preview_public_url")
	McpPreviewReservedPort                    = catalog.Key("mcp.preview_reserved_port")
	McpPreviewSandboxNotReady                 = catalog.Key("mcp.preview_sandbox_not_ready")
	McpPreviewUnreachable                     = catalog.Key("mcp.preview_unreachable")
	McpPreviewURLOk                           = catalog.Key("mcp.preview_url_ok")
	McpReadDenied                             = catalog.Key("mcp.read_denied")
	McpToolDenied                             = catalog.Key("mcp.tool_denied")
	McpTruncated                              = catalog.Key("mcp.truncated")
	McpWorkdirPlaceholder                     = catalog.Key("mcp.workdir_placeholder")
	ToolReferenceUnavailable                  = catalog.Key("tools.reference_unavailable")
)
