package mcp

import (
	"github.com/cocofhu/grasp/internal/lang"
	"github.com/cocofhu/grasp/internal/prompts"
)

// text renders a catalog entry in the language of the Agent running sessionID.
func (h *Host) text(sessionID string, key prompts.Key, args prompts.Args) string {
	return prompts.Text(h.ActiveLanguage(sessionID), key, args)
}

// message renders err in the language of the Agent running sessionID.
func (h *Host) message(sessionID string, err error) string {
	return prompts.Message(h.ActiveLanguage(sessionID), err)
}

func trunc(l lang.Tag, s string, max int) string {
	r := []rune(s)
	if len(r) <= max {
		return s
	}
	return string(r[:max]) + prompts.Text(l, prompts.McpTruncated, prompts.Args{"Runes": len(r)})
}
