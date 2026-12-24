package mcp

import (
	"github.com/cocofhu/grasp/kernel/i18n"
	mcpmsg "github.com/cocofhu/grasp/plugins/mcp/messages"
)

// MCP tool messages are always in English.
func toolPrompt(key i18n.Key, args i18n.Args) string {
	return i18n.Text(i18n.EN, key, args)
}

func toolMessage(err error) string {
	return i18n.Message(i18n.EN, err)
}

func trunc(s string, max int) string {
	r := []rune(s)
	if len(r) <= max {
		return s
	}
	return string(r[:max]) + i18n.Text(i18n.EN, mcpmsg.McpTruncated, i18n.Args{"Runes": len(r)})
}
