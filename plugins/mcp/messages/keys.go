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
	McpAskFormInvalid         = catalog.Key("mcp.ask_form_invalid")
	McpAskFormOk              = catalog.Key("mcp.ask_form_ok")
	McpAskQuestionInvalid     = catalog.Key("mcp.ask_question_invalid")
	McpAskQuestionOk          = catalog.Key("mcp.ask_question_ok")
	McpAskQuestionUnavailable = catalog.Key("mcp.ask_question_unavailable")
	McpToolDenied             = catalog.Key("mcp.tool_denied")
	McpTruncated              = catalog.Key("mcp.truncated")
)
