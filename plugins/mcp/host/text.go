package mcp

import (
	"github.com/cocofhu/grasp/internal/lang"
	"github.com/cocofhu/grasp/internal/prompts"
	mcpmsg "github.com/cocofhu/grasp/plugins/mcp/messages"
)

// MCP tool messages are always in English.
func toolPrompt(key prompts.Key, args prompts.Args) string {
	return prompts.Text(lang.EN, key, args)
}

func toolMessage(err error) string {
	return prompts.Message(lang.EN, err)
}

func trunc(s string, max int) string {
	r := []rune(s)
	if len(r) <= max {
		return s
	}
	return string(r[:max]) + prompts.Text(lang.EN, mcpmsg.McpTruncated, prompts.Args{"Runes": len(r)})
}
