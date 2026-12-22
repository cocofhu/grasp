package mcp

import (
	"github.com/cocofhu/grasp/internal/lang"
	"github.com/cocofhu/grasp/internal/prompts"
)

// MCP tool messages are always in English.
func (h *Host) text(sessionID string, key prompts.Key, args prompts.Args) string {
	return prompts.Text(lang.EN, key, args)
}

func (h *Host) message(sessionID string, err error) string {
	return prompts.Message(lang.EN, err)
}

func trunc(l lang.Tag, s string, max int) string {
	r := []rune(s)
	if len(r) <= max {
		return s
	}
	return string(r[:max]) + prompts.Text(l, prompts.McpTruncated, prompts.Args{"Runes": len(r)})
}
