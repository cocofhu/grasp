// Package messages owns the mcp plugin translations.
package messages

import (
	"embed"

	"github.com/cocofhu/grasp/kernel/i18n"
)

//go:embed locales
var files embed.FS

var catalog = i18n.MustLoad(files)

var (
	McpToolDenied = catalog.Key("mcp.tool_denied")
	McpTruncated  = catalog.Key("mcp.truncated")
)
