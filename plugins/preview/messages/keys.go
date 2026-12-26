// Package messages owns the preview plugin translations.
package messages

import (
	"embed"

	"github.com/cocofhu/grasp/kernel/i18n"
)

//go:embed locales
var files embed.FS

var catalog = i18n.MustLoad(files)

var (
	ToolSpecSetPreview        = catalog.Key("tool_spec.set_preview")
	ToolSpecSetPreviewLabel   = catalog.Key("tool_spec.set_preview_label")
	ToolSpecSetPreviewPath    = catalog.Key("tool_spec.set_preview_path")
	ToolSpecSetPreviewPort    = catalog.Key("tool_spec.set_preview_port")
	ToolSpecSetPreviewURL     = catalog.Key("tool_spec.set_preview_url")
	CommandPlaceholder        = catalog.Key("mcp.command_placeholder")
	PreviewAttached           = catalog.Key("mcp.preview_attached")
	PreviewBindDegraded       = catalog.Key("mcp.preview_bind_degraded")
	PreviewDesktop            = catalog.Key("mcp.preview_desktop")
	PreviewDetachUnknown      = catalog.Key("mcp.preview_detach_unknown")
	PreviewRuntimeUnavailable = catalog.Key("mcp.preview_runtime_unavailable")
	PreviewNoResponse         = catalog.Key("mcp.preview_no_response")
	PreviewNotListening       = catalog.Key("mcp.preview_not_listening")
	PreviewNote               = catalog.Key("mcp.preview_note")
	PreviewOk                 = catalog.Key("mcp.preview_ok")
	PreviewPicked             = catalog.Key("mcp.preview_picked")
	PreviewPortOrURL          = catalog.Key("mcp.preview_port_or_url")
	PreviewProxyURL           = catalog.Key("mcp.preview_proxy_url")
	PreviewPublicURL          = catalog.Key("mcp.preview_public_url")
	PreviewReservedPort       = catalog.Key("mcp.preview_reserved_port")
	PreviewSandboxNotReady    = catalog.Key("mcp.preview_sandbox_not_ready")
	PreviewUnreachable        = catalog.Key("mcp.preview_unreachable")
	PreviewURLOk              = catalog.Key("mcp.preview_url_ok")
	WorkdirPlaceholder        = catalog.Key("mcp.workdir_placeholder")
)
